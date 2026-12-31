package reconcile

import (
	"bytes"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"crypto/rc4"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

type pdfCipher int

const (
	pdfPlain pdfCipher = iota
	pdfRC4
	pdfAES128
	pdfAES256
)

type pdfText struct {
	x, y float64
	text string
}

type pdfPage []pdfText

func randomBytes(t testing.TB, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

func cbc(t testing.TB, key, iv, plain []byte) []byte {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, plain)
	return out
}

func rc4Of(t testing.TB, key, data []byte) []byte {
	t.Helper()
	c, err := rc4.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]byte, len(data))
	c.XORKeyStream(out, data)
	return out
}

func hardenedHash(t testing.TB, password, salt, userKey []byte) []byte {
	t.Helper()
	first := sha256.Sum256(slices.Concat(password, salt, userKey))
	k := first[:]
	for round := 0; ; round++ {
		e := cbc(t, k[:16], k[16:32], bytes.Repeat(slices.Concat(password, k, userKey), 64))
		remainder := 0
		for _, b := range e[:16] {
			remainder += int(b)
		}
		switch remainder % 3 {
		case 0:
			sum := sha256.Sum256(e)
			k = sum[:]
		case 1:
			sum := sha512.Sum384(e)
			k = sum[:]
		default:
			sum := sha512.Sum512(e)
			k = sum[:]
		}
		if round >= 63 && int(e[len(e)-1]) <= round-31 {
			return k[:32]
		}
	}
}

type pdfEncryptor struct {
	kind pdfCipher
	key  []byte
	dict string
}

var pdfPasswordPad = []byte("\x28\xBF\x4E\x5E\x4E\x75\x8A\x41\x64\x00\x4E\x56\xFF\xFA\x01\x08\x2E\x2E\x00\xB6\xD0\x68\x3E\x80\x2F\x0C\xA9\xFE\x64\x53\x69\x7A")

func newPDFEncryptor(t testing.TB, kind pdfCipher, password string, fileID []byte) pdfEncryptor {
	t.Helper()
	const permissions = -4
	perm := binary.LittleEndian.AppendUint32(nil, uint32(0xFFFFFFFC))
	switch kind {
	case pdfPlain:
		return pdfEncryptor{}
	case pdfAES256:
		pw, zero := []byte(password), make([]byte, aes.BlockSize)
		key, salts := randomBytes(t, 32), randomBytes(t, 32)
		u := slices.Concat(hardenedHash(t, pw, salts[:8], nil), salts[:16])
		ue := cbc(t, hardenedHash(t, pw, salts[8:16], nil), zero, key)
		o := slices.Concat(hardenedHash(t, pw, salts[16:24], u), salts[16:])
		oe := cbc(t, hardenedHash(t, pw, salts[24:], u), zero, key)
		block, err := aes.NewCipher(key)
		if err != nil {
			t.Fatal(err)
		}
		perms := make([]byte, aes.BlockSize)
		block.Encrypt(perms, slices.Concat(perm, []byte("\xFF\xFF\xFF\xFFTadb"), randomBytes(t, 4)))
		return pdfEncryptor{kind: kind, key: key, dict: fmt.Sprintf("<</Filter/Standard/V 5/R 6/Length 256/P %d/CF<</StdCF<</CFM/AESV3/AuthEvent/DocOpen/Length 32>>>>/StmF/StdCF/StrF/StdCF/U<%x>/UE<%x>/O<%x>/OE<%x>/Perms<%x>>>", permissions, u, ue, o, oe, perms)}
	}
	padded := slices.Concat([]byte(password), pdfPasswordPad)[:32]
	ownerKey := md5.Sum(padded)
	for range 50 {
		ownerKey = md5.Sum(ownerKey[:])
	}
	o := padded
	rounds := func(key, data []byte) []byte {
		for i := range 20 {
			step := slices.Clone(key)
			for j := range step {
				step[j] ^= byte(i)
			}
			data = rc4Of(t, step, data)
		}
		return data
	}
	o = rounds(ownerKey[:], o)
	key := md5.Sum(slices.Concat(padded, o, perm, fileID))
	for range 50 {
		key = md5.Sum(key[:])
	}
	check := md5.Sum(slices.Concat(pdfPasswordPad, fileID))
	u := slices.Concat(rounds(key[:], check[:]), make([]byte, 16))
	dict := fmt.Sprintf("<</Filter/Standard/V 2/R 3/Length 128/P %d/O<%x>/U<%x>>>", permissions, o, u)
	if kind == pdfAES128 {
		dict = fmt.Sprintf("<</Filter/Standard/V 4/R 4/Length 128/P %d/CF<</StdCF<</CFM/AESV2/AuthEvent/DocOpen/Length 16>>>>/StmF/StdCF/StrF/StdCF/O<%x>/U<%x>>>", permissions, o, u)
	}
	return pdfEncryptor{kind: kind, key: key[:], dict: dict}
}

func (e pdfEncryptor) seal(t testing.TB, object int, plain []byte) []byte {
	t.Helper()
	if e.kind == pdfPlain {
		return plain
	}
	key := e.key
	if e.kind != pdfAES256 {
		salted := slices.Concat(key, []byte{byte(object), byte(object >> 8), byte(object >> 16), 0, 0})
		if e.kind == pdfAES128 {
			salted = append(salted, "sAlT"...)
		}
		sum := md5.Sum(salted)
		key = sum[:]
	}
	if e.kind == pdfRC4 {
		return rc4Of(t, key, plain)
	}
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	iv := randomBytes(t, aes.BlockSize)
	return append(iv, cbc(t, key, iv, slices.Concat(plain, bytes.Repeat([]byte{byte(pad)}, pad)))...)
}

type pdfFont struct {
	codes map[rune]int
	runes []rune
}

func newPDFFont(pages []pdfPage) pdfFont {
	seen := map[rune]bool{}
	for r := ' '; r <= '~'; r++ {
		seen[r] = true
	}
	for _, page := range pages {
		for _, item := range page {
			for _, r := range item.text {
				seen[r] = true
			}
		}
	}
	f := pdfFont{codes: map[rune]int{}}
	for r := range seen {
		f.runes = append(f.runes, r)
	}
	slices.Sort(f.runes)
	for i, r := range f.runes {
		f.codes[r] = i + 1
	}
	return f
}

func (f pdfFont) show(text string) string {
	var out strings.Builder
	for i, r := range []rune(text) {
		if i > 0 {
			out.WriteString(" -10 ")
		}
		fmt.Fprintf(&out, "<%04X>", f.codes[r])
	}
	return "[" + out.String() + "] TJ"
}

func (f pdfFont) toUnicode() []byte {
	var out strings.Builder
	out.WriteString("/CIDInit /ProcSet findresource begin 12 dict begin begincmap /CMapName /Synthetic def /CMapType 2 def\n1 begincodespacerange <0000> <FFFF> endcodespacerange\n")
	ascii := '~' - ' ' + 1
	fmt.Fprintf(&out, "1 beginbfrange <0001> <%04X> <0020> endbfrange\n", ascii)
	rest := f.runes[ascii:]
	if len(rest) > 1 {
		fmt.Fprintf(&out, "1 beginbfrange <%04X> <%04X> [<%s> <%s>] endbfrange\n", ascii+1, ascii+2, utf16Hex(rest[0]), utf16Hex(rest[1]))
		rest = rest[2:]
	}
	for chunk := range slices.Chunk(rest, 100) {
		fmt.Fprintf(&out, "%d beginbfchar\n", len(chunk))
		for _, r := range chunk {
			fmt.Fprintf(&out, "<%04X> <%s>\n", f.codes[r], utf16Hex(r))
		}
		out.WriteString("endbfchar\n")
	}
	out.WriteString("endcmap end end")
	return []byte(out.String())
}

func utf16Hex(r rune) string {
	var out []byte
	for _, unit := range utf16.AppendRune(nil, r) {
		out = binary.BigEndian.AppendUint16(out, unit)
	}
	return strings.ToUpper(hex.EncodeToString(out))
}

func buildPDF(t testing.TB, kind pdfCipher, password string, pages []pdfPage) []byte {
	t.Helper()
	font := newPDFFont(pages)
	fileID := randomBytes(t, 16)
	enc := newPDFEncryptor(t, kind, password, fileID)
	var out bytes.Buffer
	var offsets []int
	out.WriteString("%PDF-1.7\n%\xE2\xE3\xCF\xD3\n")
	object := func(body string) {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	stream := func(plain []byte) {
		var packed bytes.Buffer
		w := zlib.NewWriter(&packed)
		if _, err := w.Write(plain); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		data := enc.seal(t, len(offsets)+1, packed.Bytes())
		object(fmt.Sprintf("<</Filter/FlateDecode/Length %d>>\nstream\n%s\nendstream", len(data), data))
	}
	const firstPage = 7
	kids := make([]string, len(pages))
	for i := range pages {
		kids[i] = fmt.Sprintf("%d 0 R", firstPage+2*i)
	}
	object("<</Type/Catalog/Pages 2 0 R>>")
	object(fmt.Sprintf("<</Type/Pages/Count %d/Kids[%s]>>", len(pages), strings.Join(kids, " ")))
	object("<</Type/Font/Subtype/Type0/BaseFont/SyntheticCJK/Encoding/Identity-H/DescendantFonts[4 0 R]/ToUnicode 6 0 R>>")
	object(fmt.Sprintf("<</Type/Font/Subtype/CIDFontType2/BaseFont/SyntheticCJK/CIDSystemInfo<</Registry<%x>/Ordering<%x>/Supplement 0>>/FontDescriptor 5 0 R/DW 1000/W[1 %d 500]>>",
		enc.seal(t, 4, []byte("Adobe")), enc.seal(t, 4, []byte("Identity")), '~'-' '+1))
	object("<</Type/FontDescriptor/FontName/SyntheticCJK/Flags 4/FontBBox[0 -200 1000 800]/ItalicAngle 0/Ascent 800/Descent -200/CapHeight 700/StemV 80>>")
	stream(font.toUnicode())
	for i, page := range pages {
		object(fmt.Sprintf("<</Type/Page/Parent 2 0 R/MediaBox[0 0 595 842]/Resources<</Font<</F1 3 0 R>>>>/Contents %d 0 R>>", firstPage+2*i+1))
		var content strings.Builder
		for _, item := range page {
			fmt.Fprintf(&content, "BT /F1 9 Tf 1 0 0 1 %.2f %.2f Tm %s ET\n", item.x, item.y, font.show(item.text))
		}
		stream([]byte(content.String()))
	}
	encrypt := ""
	if enc.kind != pdfPlain {
		object(enc.dict)
		encrypt = fmt.Sprintf("/Encrypt %d 0 R", len(offsets))
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&out, "trailer\n<</Size %d/Root 1 0 R/ID[<%x><%x>]%s>>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, fileID, fileID, encrypt, xref)
	return out.Bytes()
}

func statementPages(header []string, rows [][]string, footer string, perPage int) []pdfPage {
	columns := []float64{40, 110, 260, 340, 420, 500}
	var pages []pdfPage
	for chunk := range slices.Chunk(rows, perPage) {
		page := pdfPage{{x: 40, y: 800, text: "範例銀行 綜合月對帳單"}}
		y := 760.0
		for _, row := range append([][]string{header}, chunk...) {
			for i, cell := range row {
				if cell != "" {
					page = append(page, pdfText{x: columns[i], y: y, text: cell})
				}
			}
			y -= 16
		}
		pages = append(pages, page)
	}
	if footer != "" {
		last := len(pages) - 1
		pages[last] = append(pages[last], pdfText{x: 40, y: 60, text: footer})
	}
	return pages
}
