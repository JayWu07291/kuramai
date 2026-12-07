package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const mygoModule = "github.com/egoist/mygo"
const mygoRepoURL = "https://github.com/egoist/mygo.git"

type ResolvedSource struct {
	Version   string
	Lang      string
	Subdir    string
	ModDir    string
	DocsDir   string
	CacheFile string
	CacheHit  bool
	Origin    string
}

func langToSubdir(lang string) (string, string, error) {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "", "en", "docs":
		return "en", "docs", nil
	case "zh", "zh-tw", "zh-cn", "docs-zh":
		return "zh", "docs-zh", nil
	default:
		return "", "", fmt.Errorf("unsupported --lang %q (expected en or zh)", lang)
	}
}

func cacheBaseDir() string {
	if env := strings.TrimSpace(os.Getenv("MYGO_DOCS_CACHE_DIR")); env != "" {
		return env
	}
	if dir, err := os.UserCacheDir(); err == nil && dir != "" {
		return filepath.Join(dir, "mygo-docs")
	}
	return filepath.Join(os.TempDir(), "mygo-docs")
}

func cacheFilePath(base, version, lang string) string {
	safeVer := strings.ReplaceAll(version, "/", "_")
	return filepath.Join(base, safeVer, lang, "index.json")
}

func resolveModule(version string) (ver, dir, origin string, err error) {
	if strings.TrimSpace(version) == "" {
		out, err := exec.Command("go", "list", "-m", "-f", "{{.Version}}|{{.Dir}}", mygoModule).Output()
		if err != nil {
			return "", "", "", fmt.Errorf("resolve pinned %s via go list -m: %w", mygoModule, err)
		}
		parts := strings.SplitN(strings.TrimSpace(string(out)), "|", 2)
		if len(parts) != 2 || parts[0] == "" {
			return "", "", "", fmt.Errorf("unexpected go list -m output: %q", string(out))
		}
		ver, dir = parts[0], parts[1]
		if dir != "" {
			if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
				return ver, dir, "go-list-m", nil
			}
		}
		return resolveVersionDir(ver)
	}
	return resolveVersionDir(strings.TrimSpace(version))
}

func resolveVersionDir(ver string) (string, string, string, error) {
	if cacheOut, err := exec.Command("go", "env", "GOMODCACHE").Output(); err == nil {
		modCache := strings.TrimSpace(string(cacheOut))
		if modCache != "" {
			candidate := filepath.Join(modCache, filepath.FromSlash(mygoModule)+"@"+ver)
			if info, statErr := os.Stat(candidate); statErr == nil && info.IsDir() {
				return ver, candidate, "gomodcache", nil
			}
		}
	}

	dlOut, err := exec.Command("go", "mod", "download", "-json", mygoModule+"@"+ver).Output()
	if err == nil {
		var meta struct {
			Version string `json:"Version"`
			Dir     string `json:"Dir"`
			Error   string `json:"Error"`
		}
		if jsonErr := json.Unmarshal(dlOut, &meta); jsonErr == nil && meta.Error == "" && meta.Dir != "" {
			v := meta.Version
			if v == "" {
				v = ver
			}
			return v, meta.Dir, "go-mod-download", nil
		}
	}

	srcDir, gitErr := fetchGitSparseDocs(ver)
	if gitErr != nil {
		return "", "", "", fmt.Errorf("unable to locate %s@%s in GOMODCACHE, go mod download, or git fallback: %w", mygoModule, ver, gitErr)
	}
	return ver, srcDir, "git-sparse-fallback", nil
}

func fetchGitSparseDocs(ver string) (string, error) {
	dst := filepath.Join(cacheBaseDir(), strings.ReplaceAll(ver, "/", "_"), "src")
	if info, err := os.Stat(filepath.Join(dst, "docs")); err == nil && info.IsDir() {
		return dst, nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		dst = filepath.Join(os.TempDir(), "mygo-docs", strings.ReplaceAll(ver, "/", "_"), "src")
		if info, statErr := os.Stat(filepath.Join(dst, "docs")); statErr == nil && info.IsDir() {
			return dst, nil
		}
		if err2 := os.MkdirAll(filepath.Dir(dst), 0o755); err2 != nil {
			return "", err2
		}
	}
	_ = os.RemoveAll(dst)
	cmd := exec.Command("git", "clone", "--depth", "1", "--branch", ver, "--filter=blob:none", "--sparse", mygoRepoURL, dst)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("git clone %s: %w (%s)", ver, err, strings.TrimSpace(string(out)))
	}
	sp := exec.Command("git", "-C", dst, "sparse-checkout", "set", "docs", "docs-zh")
	if out, err := sp.CombinedOutput(); err != nil {
		return "", fmt.Errorf("git sparse-checkout: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return dst, nil
}

func loadOrBuildIndex(version, lang string, rebuild bool) (*Index, ResolvedSource, error) {
	normLang, subdir, err := langToSubdir(lang)
	if err != nil {
		return nil, ResolvedSource{}, err
	}
	ver, modDir, origin, err := resolveModule(version)
	if err != nil {
		return nil, ResolvedSource{}, err
	}
	docsDir := filepath.Join(modDir, subdir)
	if info, statErr := os.Stat(docsDir); statErr != nil || !info.IsDir() {
		fallbackDir, fbErr := fetchGitSparseDocs(ver)
		if fbErr != nil {
			return nil, ResolvedSource{}, fmt.Errorf("docs directory %s missing and git fallback failed: %w", docsDir, fbErr)
		}
		modDir = fallbackDir
		docsDir = filepath.Join(modDir, subdir)
		origin = "git-sparse-fallback"
	}

	base := cacheBaseDir()
	cf := cacheFilePath(base, ver, normLang)
	if !rebuild {
		if idx, ok := tryReadIndex(cf, ver, normLang, docsDir); ok {
			return idx, ResolvedSource{
				Version:   ver,
				Lang:      normLang,
				Subdir:    subdir,
				ModDir:    modDir,
				DocsDir:   docsDir,
				CacheFile: cf,
				CacheHit:  true,
				Origin:    origin,
			}, nil
		}
		tmpCF := cacheFilePath(filepath.Join(os.TempDir(), "mygo-docs"), ver, normLang)
		if tmpCF != cf {
			if idx, ok := tryReadIndex(tmpCF, ver, normLang, docsDir); ok {
				return idx, ResolvedSource{
					Version:   ver,
					Lang:      normLang,
					Subdir:    subdir,
					ModDir:    modDir,
					DocsDir:   docsDir,
					CacheFile: tmpCF,
					CacheHit:  true,
					Origin:    origin,
				}, nil
			}
		}
	}

	idx, err := buildIndex(ver, normLang, subdir, modDir, docsDir)
	if err != nil {
		return nil, ResolvedSource{}, err
	}
	writtenPath, err := writeIndexWithFallback(cf, ver, normLang, &idx)
	if err != nil {
		return nil, ResolvedSource{}, err
	}
	return &idx, ResolvedSource{
		Version:   ver,
		Lang:      normLang,
		Subdir:    subdir,
		ModDir:    modDir,
		DocsDir:   docsDir,
		CacheFile: writtenPath,
		CacheHit:  false,
		Origin:    origin,
	}, nil
}

func tryReadIndex(path, ver, lang, docsDir string) (*Index, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var idx Index
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, false
	}
	if idx.Schema != indexSchemaVersion || idx.Version != ver || idx.Lang != lang || idx.DocsDir != docsDir {
		return nil, false
	}
	return &idx, true
}

func writeIndexWithFallback(primary, ver, lang string, idx *Index) (string, error) {
	data, err := json.Marshal(idx)
	if err != nil {
		return "", err
	}
	if err := atomicWriteFile(primary, data); err == nil {
		return primary, nil
	}
	fallback := cacheFilePath(filepath.Join(os.TempDir(), "mygo-docs"), ver, lang)
	if fallback == primary {
		return "", errors.New("failed to write index cache")
	}
	if err := atomicWriteFile(fallback, data); err != nil {
		return "", err
	}
	return fallback, nil
}

func atomicWriteFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "index-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
