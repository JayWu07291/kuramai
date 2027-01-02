package guitest

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type request struct {
	ID     int            `json:"id"`
	Method string         `json:"method"`
	Params map[string]any `json:"params"`
}

type rawAnswer map[string]any

func serve(t *testing.T, answer func(request) any) *Client {
	t.Helper()
	dir, err := shortTempDir()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "a.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		lines := bufio.NewScanner(conn)
		for lines.Scan() {
			var req request
			if err := json.Unmarshal(lines.Bytes(), &req); err != nil {
				return
			}
			res := map[string]any{"id": req.ID}
			switch v := answer(req).(type) {
			case nil:
				continue
			case rawAnswer:
				res = v
				res["id"] = req.ID
			case *ProtocolError:
				res["error"] = v
			default:
				res["result"] = v
			}
			if json.NewEncoder(conn).Encode(res) != nil {
				return
			}
		}
	}()
	c, err := DialTimeout(sock, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

var done = map[string]any{}

func TestRequestsCarryTheirMethodWindowAndRisingID(t *testing.T) {
	var got []request
	c := serve(t, func(r request) any { got = append(got, r); return done })
	c.SetWindow(3)
	for _, err := range []error{
		c.Press("save"), c.PressID("42"), c.Fill("name", "現金"), c.Idle(2 * time.Second), c.Menu("檔案", "新增"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	want := []request{
		{1, "act", map[string]any{"window": 3.0, "key": "save", "action": "press"}},
		{2, "act", map[string]any{"window": 3.0, "id": "42", "action": "press"}},
		{3, "act", map[string]any{"window": 3.0, "key": "name", "action": "setValue", "text": "現金"}},
		{4, "idle", map[string]any{"window": 3.0, "timeout": 2000.0}},
		{5, "menu", map[string]any{"window": 3.0, "path": []any{"檔案", "新增"}}},
	}
	wantJSON, _ := json.Marshal(want)
	gotJSON, _ := json.Marshal(got)
	if !bytes.Equal(gotJSON, wantJSON) {
		t.Errorf("送出\n%s\n要\n%s", gotJSON, wantJSON)
	}
}

func TestWindowsAndTreeDecodeTheWireFields(t *testing.T) {
	c := serve(t, func(r request) any {
		if r.Method == "windows" {
			return json.RawMessage(`{"windows":[{"id":1,"title":"Kuramai","kind":"content","focused":true,"visible":true}]}`)
		}
		return json.RawMessage(`{"window":1,"nodes":[{"id":"15956256791619451359","role":"tab","key":"tab-home","label":"首頁","bounds":{"x":1,"y":2,"width":30,"height":40},"states":["focusable","checked"]}]}`)
	})
	windows, err := c.Windows()
	if err != nil {
		t.Fatal(err)
	}
	if want := (WindowInfo{ID: 1, Title: "Kuramai", Kind: "content", Focused: true, Visible: true}); !slices.Equal(windows, []WindowInfo{want}) {
		t.Errorf("視窗 %+v，要 %+v", windows, want)
	}
	nodes, err := c.Tree()
	if err != nil {
		t.Fatal(err)
	}
	home, ok := FindKey(nodes, "tab-home")
	if !ok || home.ID != "15956256791619451359" || home.Bounds != (Rect{1, 2, 30, 40}) || !home.Is("checked") || home.Is("disabled") {
		t.Errorf("首頁分頁讀成 %+v（found=%v）", home, ok)
	}
}

func TestProtocolErrorKeepsItsCodeAndTheConnection(t *testing.T) {
	c := serve(t, func(r request) any {
		if r.Method == "act" {
			return &ProtocolError{Code: "no_element", Message: "no element has the key"}
		}
		return done
	})
	err := c.Press("missing")
	var failure *ProtocolError
	if !errors.As(err, &failure) || failure.Code != "no_element" {
		t.Fatalf("錯誤 %v，要 no_element", err)
	}
	if !strings.Contains(err.Error(), "missing") {
		t.Errorf("錯誤 %q 沒有指出是哪個 key", err)
	}
	if err := c.Idle(time.Second); err != nil {
		t.Errorf("協定錯誤後連線不能用了：%v", err)
	}
}

func TestAnswerWithoutAReplyTimesOutAndBreaksTheConnection(t *testing.T) {
	c := serve(t, func(request) any { return nil })
	if err := c.call("idle", nil, 50*time.Millisecond, nil); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("錯誤 %v，要逾時", err)
	}
	if err := c.Press("save"); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("逾時後又送出請求：%v", err)
	}
}

func TestAnswersMustHaveEitherAResultOrAnError(t *testing.T) {
	for name, answer := range map[string]rawAnswer{
		"都沒有":           {},
		"result 是 null": {"result": nil},
		"兩個都有":          {"result": done, "error": ProtocolError{Code: "failed", Message: "x"}},
	} {
		t.Run(name, func(t *testing.T) {
			c := serve(t, func(request) any { return answer })
			if err := c.Press("save"); err == nil {
				t.Error("不合協定的回應當成成功")
			}
			if nodes, err := c.Tree(); err == nil {
				t.Errorf("不合協定的回應讀出 %v", nodes)
			}
		})
	}
}

func TestConcurrentCallsOnOneClientEachGetTheirAnswer(t *testing.T) {
	pressed := map[string]int{}
	c := serve(t, func(r request) any {
		if r.Method == "tree" {
			return json.RawMessage(`{"nodes":[{"id":"1","key":"save"}]}`)
		}
		key, _ := r.Params["key"].(string)
		pressed[key]++
		return &ProtocolError{Code: "no_element", Message: key}
	})
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			key := strconv.Itoa(i)
			var failure *ProtocolError
			if err := c.Press(key); !errors.As(err, &failure) || failure.Message != key {
				t.Errorf("按 %s 收到 %v", key, err)
			}
			c.SetWindow(i)
			c.SetTouch(i%2 == 0)
			if nodes, err := c.Tree(); err != nil || !HasKey(nodes, "save") {
				t.Errorf("讀到 %v（%v）", nodes, err)
			}
		})
	}
	wg.Wait()
	if len(pressed) != 20 {
		t.Errorf("送到的按鍵 %v，要 20 個", pressed)
	}
}

func TestCloseInterruptsCallsInFlight(t *testing.T) {
	arrived := make(chan struct{})
	c := serve(t, func(request) any { close(arrived); return nil })
	var calls, closes sync.WaitGroup
	for range 4 {
		calls.Go(func() {
			if err := c.Press("save"); !errors.Is(err, net.ErrClosed) {
				t.Errorf("關閉後呼叫收到 %v", err)
			}
		})
	}
	<-arrived
	for range 4 {
		closes.Go(func() {
			if err := c.Close(); err != nil {
				t.Errorf("重複關閉：%v", err)
			}
		})
	}
	closes.Wait()
	calls.Wait()
}

func TestTouchMarksPointerEventsOnly(t *testing.T) {
	events := []map[string]any{{"type": "click", "x": 1, "y": 2}, {"type": "text", "text": "120"}}
	for _, touch := range []bool{false, true} {
		var sent []any
		c := serve(t, func(r request) any { sent = r.Params["events"].([]any); return done })
		c.SetTouch(touch)
		if err := c.Input(events); err != nil {
			t.Fatal(err)
		}
		_, click := sent[0].(map[string]any)["touch"]
		_, text := sent[1].(map[string]any)["touch"]
		if click != touch || text {
			t.Errorf("Touch=%v 時點擊帶 touch=%v、文字帶 touch=%v", touch, click, text)
		}
	}
	if _, changed := events[0]["touch"]; changed {
		t.Error("Input 改動了呼叫的人傳入的事件")
	}
}

func TestTapClicksTheMiddleOfTheElement(t *testing.T) {
	var click map[string]any
	c := serve(t, func(r request) any {
		if r.Method == "tree" {
			return map[string]any{"nodes": []any{map[string]any{"id": "1", "key": "save", "bounds": map[string]any{"x": 10, "y": 20, "width": 100, "height": 50}}}}
		}
		click = r.Params["events"].([]any)[0].(map[string]any)
		return done
	})
	if err := c.Tap("save"); err != nil {
		t.Fatal(err)
	}
	if want := map[string]any{"type": "click", "x": 60.0, "y": 45.0}; !maps.Equal(click, want) {
		t.Errorf("點在 %v，要 %v", click, want)
	}
	if err := c.Tap("missing"); err == nil {
		t.Error("點不存在的 key 沒有錯誤")
	}
}

func TestTapSendsNothingToATargetItCannotHit(t *testing.T) {
	node := func(width, height float64, states ...string) map[string]any {
		return map[string]any{"id": "1", "key": "save", "bounds": map[string]any{"width": width, "height": height}, "states": states}
	}
	for name, nodes := range map[string][]any{
		"沒有這個 key": {},
		"重複的 key":  {node(10, 10), node(10, 10)},
		"不能按":      {node(10, 10, "focusable", "disabled")},
		"在畫面外":     {node(10, 10, "offscreen")},
		"沒有寬度":     {node(0, 10)},
		"沒有高度":     {node(10, 0)},
	} {
		t.Run(name, func(t *testing.T) {
			var inputs atomic.Int32
			c := serve(t, func(r request) any {
				if r.Method == "tree" {
					return map[string]any{"nodes": nodes}
				}
				inputs.Add(1)
				return done
			})
			if err := c.Tap("save"); err == nil {
				t.Error("沒有錯誤")
			}
			if n := inputs.Load(); n != 0 {
				t.Errorf("送出 %d 次 input", n)
			}
		})
	}
}

func TestCaptureReturnsThePNG(t *testing.T) {
	var shot bytes.Buffer
	if err := png.Encode(&shot, image.NewGray(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	c := serve(t, func(request) any { return map[string]any{"png": shot.Bytes(), "width": 3, "height": 2} })
	got, err := c.Capture()
	if err != nil {
		t.Fatal(err)
	}
	if size, err := png.DecodeConfig(bytes.NewReader(got)); err != nil || size.Width != 3 || size.Height != 2 {
		t.Errorf("截圖解出 %dx%d（%v），要 3x2", size.Width, size.Height, err)
	}
}

func TestWaitsPollUntilTheTreeChanges(t *testing.T) {
	reads := 0
	c := serve(t, func(request) any {
		if reads++; reads < 3 {
			return map[string]any{"nodes": []any{map[string]any{"id": "1", "key": "skeleton", "role": "progress"}}}
		}
		return map[string]any{"nodes": []any{map[string]any{"id": "2", "key": "list", "label": "午餐 $-120"}}}
	})
	for _, err := range []error{c.WaitKey(time.Second, "list"), c.WaitGone(time.Second, "skeleton"), c.WaitText(time.Second, "$-120")} {
		if err != nil {
			t.Error(err)
		}
	}
	err := c.WaitKey(200*time.Millisecond, "never")
	if err == nil || !strings.Contains(err.Error(), "never") || !strings.Contains(err.Error(), "午餐") {
		t.Errorf("逾時的錯誤 %v，要有等待的 key 和當時的畫面", err)
	}
}

func TestWaitsGiveUpAtTheirDeadlineAndKeepTheConnection(t *testing.T) {
	const slow = 200 * time.Millisecond
	c := serve(t, func(request) any {
		time.Sleep(slow)
		return json.RawMessage(`{"nodes":[{"id":"1","key":"save"}]}`)
	})
	start := time.Now()
	err := c.WaitKey(20*time.Millisecond, "save")
	if took := time.Since(start); took >= slow/2 {
		t.Errorf("等了 %v，要在 20ms 左右放棄", took)
	}
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("錯誤 %v，要逾時", err)
	}
	if nodes, err := c.Tree(); err != nil || !HasKey(nodes, "save") {
		t.Errorf("等待逾時後讀到 %v（%v）", nodes, err)
	}
}

func TestDialTimeoutWaitsForTheSocket(t *testing.T) {
	dir, err := shortTempDir()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "a.sock")
	if _, err := DialTimeout(sock, 30*time.Millisecond); err == nil {
		t.Fatal("沒有 socket 卻連上了")
	}
	listening := make(chan net.Listener, 1)
	time.AfterFunc(50*time.Millisecond, func() {
		l, err := net.Listen("unix", sock)
		if err != nil {
			t.Error(err)
		}
		listening <- l
	})
	c, err := DialTimeout(sock, 5*time.Second)
	if l := <-listening; l != nil {
		defer func() { _ = l.Close() }()
	}
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
}

func TestDuplicateKeysCountsOnlyRepeatedKeys(t *testing.T) {
	nodes := []Node{{Key: "sync"}, {Key: "sync"}, {Key: "theme"}, {Key: 7.0}, {Key: 7.0}, {Key: 7.0}, {}, {}, {Key: ""}, {Key: ""}}
	if got, want := DuplicateKeys(nodes), map[string]int{"sync": 2, "7": 3}; !maps.Equal(got, want) {
		t.Errorf("重複的 key %v，要 %v", got, want)
	}
}

func TestFormatTreeIndentsChildrenUnderTheirParent(t *testing.T) {
	got := FormatTree([]Node{
		{ID: "1", Role: "tabList", Key: "tab-capsule", Label: "分頁"},
		{ID: "2", Parent: "1", Role: "tab", Key: "tab-home", Label: "首頁", States: []string{"focusable", "checked"}},
		{ID: "3", Role: "textField", Value: "現金"},
	})
	want := "tabList key=tab-capsule \"分頁\"\n  tab key=tab-home \"首頁\" [focusable checked]\ntextField value=\"現金\"\n"
	if got != want {
		t.Errorf("得到\n%s要\n%s", got, want)
	}
}

func TestSocketDirectoryStaysShortUnderALongTempDir(t *testing.T) {
	long := filepath.Join(t.TempDir(), strings.Repeat("x", 100))
	if err := os.Mkdir(long, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, long)
	}
	dir, err := shortTempDir()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if sock := filepath.Join(dir, "a.sock"); !fitsSocketPath(sock) {
		t.Errorf("%s 放不進 sun_path", sock)
	}
	if left, err := os.ReadDir(long); err != nil || len(left) != 0 {
		t.Errorf("太長的暫存目錄裡留下 %v（%v）", left, err)
	}
}
