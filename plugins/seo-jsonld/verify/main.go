// Command verify exercises a built seo-jsonld.wasm through wazero using the
// host's call protocol (internal/plugin/manager.go: kp_alloc then kp_dispatch,
// response read as [uint32 LE len][JSON]), so the plugin can be checked without
// starting the Kernpad server.
//
//	go run ./plugins/seo-jsonld/verify -wasm plugins/catalog/seo-jsonld.wasm
//	go run ./plugins/seo-jsonld/verify -wasm ... -mode host   # reproduce host
//
// Two modes:
//
//	wasi (default) registers wasi_snapshot_preview1 before instantiating, which
//	          is what any Go-compiled WASI module needs. All ABI assertions run.
//	host      mirrors manager.go exactly, which does *not* instantiate WASI. It
//	          exists to document that a Go-built module cannot load there and
//	          reports the exact wazero error.
package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

const (
	hookSlotRender   = 2
	hookAfterSave    = 3
	hookAfterPublish = 4
)

type payload struct {
	Slot string `json:"slot"`
	Page page   `json:"page"`
}

type page struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Type        string `json:"type"`
	Description string `json:"description"`
	Published   string `json:"published"`
	Author      string `json:"author"`
	Site        string `json:"site"`
}

type host struct {
	ctx      context.Context
	mod      api.Module
	dispatch api.Function
	alloc    api.Function
}

func main() {
	wasmPath := flag.String("wasm", "plugins/catalog/seo-jsonld.wasm", "path to the plugin wasm")
	mode := flag.String("mode", "wasi", "wasi (register WASI, full checks) or host (exact manager.go behaviour)")
	flag.Parse()

	ctx := context.Background()
	runtime := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().
		WithMemoryLimitPages(1024).
		WithCloseOnContextDone(true))
	defer runtime.Close(ctx)

	src, err := os.ReadFile(*wasmPath)
	fatalIf(err, "read wasm")
	compiled, err := runtime.CompileModule(ctx, src)
	fatalIf(err, "compile")

	imports, exports := scanNames(src)
	fmt.Printf("wasm:    %s (%d bytes)\n", *wasmPath, len(src))
	fmt.Printf("imports: %d (%s)\n", len(imports), summarizeImports(imports))
	fmt.Printf("exports: %s\n", strings.Join(exports, ", "))
	// Names come from the wasm export section, so a build mode that exports
	// _start instead of _initialize is caught here rather than at call time.
	for _, need := range []string{"kp_alloc", "kp_dispatch", "memory", "_initialize"} {
		if !containsStr(exports, need) {
			fatalf("export section is missing %q (exports: %s)", need, strings.Join(exports, ", "))
		}
	}

	if *mode == "host" {
		// Reproduce internal/plugin/manager.go: no WASI module is registered.
		_, err := runtime.InstantiateModule(ctx, compiled, moduleConfig())
		if err != nil {
			fmt.Printf("HOST MODE: instantiate failed as expected: %v\n", err)
			fmt.Println("HOST MODE: manager.go would reject every Go-built plugin; see README 遗留问题")
			return
		}
		fatalf("HOST MODE: expected the missing WASI import to fail instantiation, but it did not")
	}

	if _, err := wasi_snapshot_preview1.Instantiate(ctx, runtime); err != nil {
		fatalIf(err, "instantiate wasi_snapshot_preview1")
	}
	mod, err := runtime.InstantiateModule(ctx, compiled, moduleConfig())
	fatalIf(err, "instantiate")
	defer mod.Close(ctx)

	h := &host{ctx: ctx, mod: mod}
	t := &check{}
	if mod.Memory() == nil {
		fatalf("module exports no memory")
	}
	// A Go WASI reactor must have its runtime initialized exactly once before
	// any wasmexport function is called (runtime.notInitialized otherwise). Go
	// names that export _initialize; some toolchains keep the internal
	// _rt0_wasm_wasip1_lib symbol, so accept either.
	initName := ""
	for _, name := range []string{"_initialize", "_rt0_wasm_wasip1_lib"} {
		if fn := mod.ExportedFunction(name); fn != nil {
			if _, err := fn.Call(ctx); err != nil {
				fatalf("runtime init %s: %v", name, err)
			}
			initName = name
			break
		}
	}
	if initName == "" {
		fatalf("module has no runtime init export (_initialize)")
	}
	fmt.Printf("init:    called %s once (GO runtime ready)\n", initName)
	if mod.ExportedFunction("kp_alloc") == nil {
		fatalf("missing export \"kp_alloc\"")
	}
	if mod.ExportedFunction("kp_dispatch") == nil {
		fatalf("missing export \"kp_dispatch\"")
	}
	h.alloc = mod.ExportedFunction("kp_alloc")
	h.dispatch = mod.ExportedFunction("kp_dispatch")

	// 1. Article rendering for a post in the head slot.
	out := h.render(t, hookSlotRender, payload{Slot: "head", Page: page{
		Title:       "文章标题",
		URL:         "https://site/posts/slug",
		Type:        "post",
		Description: "摘要",
		Published:   "2026-12-09T04:00:00+08:00",
		Author:      "admin",
		Site:        "站点名",
	}})
	mustContain(t, out, `application/ld+json`)
	mustContain(t, out, `"@type":"Article"`)
	mustContain(t, out, `"@context":"https://schema.org"`)
	mustContain(t, out, `"headline":"文章标题"`)
	mustContain(t, out, `"author":{"@type":"Person","name":"admin"}`)
	mustContain(t, out, `"publisher":{"@type":"Organization","name":"站点名"}`)
	mustContain(t, out, `"datePublished":"2026-12-09T04:00:00+08:00"`)
	ld := extractLD(t, out)
	if got := ld["headline"]; got != "文章标题" {
		fatalf("headline round-trip = %v", got)
	}
	if n := strings.Count(out, "</script>"); n != 1 {
		fatalf("expected exactly one closing </script>, got %d", n)
	}
	fmt.Printf("post   -> %.300s\n", out)

	// 2. A hostile title must be JSON-escaped, never break out of the script
	// element, and must still round-trip byte-for-byte.
	hostile := `He said "hi" \ and </script><img src=x onerror=alert(1)> <b> & done`
	out = h.render(t, hookSlotRender, payload{Slot: "head", Page: page{
		Title: hostile, URL: "https://site/posts/x", Type: "post", Author: "a", Site: "s",
	}})
	for _, bad := range []string{"</script><img", "<img", "<b>", "& done"} {
		if strings.Contains(out, bad) {
			fatalf("hostile title leaked raw markup %q: %s", bad, out)
		}
	}
	if !strings.Contains(out, `\u003c`) {
		fatalf("expected \\u003c escaping in %s", out)
	}
	if n := strings.Count(out, "</script>"); n != 1 {
		fatalf("hostile title broke the script element (%d closings)", n)
	}
	ld = extractLD(t, out)
	if ld["headline"] != hostile {
		fatalf("hostile headline round-trip mismatch:\n got %q\nwant %q", ld["headline"], hostile)
	}
	fmt.Printf("escape -> %.300s\n", out)

	// 3. page type -> WebPage, empty description omitted.
	out = h.render(t, hookSlotRender, payload{Slot: "head", Page: page{
		Title: "关于", URL: "https://site/about", Type: "page", Author: "admin", Site: "站点名",
	}})
	mustContain(t, out, `"@type":"WebPage"`)
	if strings.Contains(out, `"description"`) {
		fatalf("empty description should be omitted: %s", out)
	}
	fmt.Printf("page   -> %.300s\n", out)

	// 4. Non-head slots must render nothing.
	for _, slot := range []string{"header", "content_start", "content_end", "footer", "scripts"} {
		if got := h.render(t, hookSlotRender, payload{Slot: slot, Page: page{Title: "t", URL: "https://s/x"}}); got != "" {
			fatalf("slot %s rendered %q, want empty", slot, got)
		}
	}
	// Missing page / URL also yields empty html.
	if got := h.render(t, hookSlotRender, payload{Slot: "head"}); got != "" {
		fatalf("head without url rendered %q", got)
	}
	fmt.Println("slots  -> all non-head slots and empty url return empty html")

	// 5. Foreign hooks return the null pointer (no output).
	for _, hook := range []uint32{hookAfterSave, hookAfterPublish, 1, 99} {
		if ptr := h.callPtr(t, hook, `{"slot":"head","page":{"url":"https://s/x"}}`); ptr != 0 {
			fatalf("hook %d returned %d, want 0", hook, ptr)
		}
	}
	fmt.Println("hooks  -> after.save/after.publish/filter/unknown return 0")

	// 6. A large title still fits and stays valid JSON.
	big := strings.Repeat("长标题 \"x\" ", 300)
	out = h.render(t, hookSlotRender, payload{Slot: "head", Page: page{
		Title: strings.TrimSpace(big), URL: "https://site/posts/long", Type: "post", Description: big,
	}})
	ld = extractLD(t, out)
	if ld["headline"] != strings.TrimSpace(big) {
		fatalf("long headline round-trip mismatch (len %d)", len(fmt.Sprint(ld["headline"])))
	}
	fmt.Printf("long   -> %d chars html, valid ld+json\n", len(out))

	fmt.Println("ALL CHECKS PASSED")
}

func moduleConfig() wazero.ModuleConfig {
	// Exactly the host's config: notably WithStartFunctions() with no names, so
	// neither _start nor _initialize is called; only the ABI exports are used.
	return wazero.NewModuleConfig().
		WithName("kp_seo-jsonld").
		WithStartFunctions().
		WithSysNanotime().
		WithSysWalltime()
}

// render calls the plugin and decodes {"html":...}.
func (h *host) render(t *check, hook uint32, p payload) string {
	t.Helper()
	raw, _ := json.Marshal(p)
	ptr, err := h.alloc.Call(h.ctx, uint64(len(raw)))
	if err != nil || len(ptr) == 0 || uint32(ptr[0]) == 0 {
		t.Fatalf("kp_alloc failed: %v", err)
	}
	addr := uint32(ptr[0])
	if !h.mod.Memory().Write(addr, raw) {
		t.Fatalf("memory write failed")
	}
	res, err := h.dispatch.Call(h.ctx, uint64(hook), uint64(addr), uint64(len(raw)))
	if err != nil || len(res) == 0 {
		t.Fatalf("kp_dispatch failed: %v", err)
	}
	outPtr := uint32(res[0])
	if outPtr == 0 {
		t.Fatalf("hook %d produced no output", hook)
	}
	hdr, ok := h.mod.Memory().Read(outPtr, 4)
	if !ok {
		t.Fatalf("bad response pointer")
	}
	n := binary.LittleEndian.Uint32(hdr)
	if n > 4<<20 {
		t.Fatalf("response too large: %d", n)
	}
	body, ok := h.mod.Memory().Read(outPtr+4, n)
	if !ok {
		t.Fatalf("bad response body")
	}
	var resp struct {
		HTML string `json:"html"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("response is not JSON: %v (%.200s)", err, body)
	}
	return resp.HTML
}

// callPtr calls the plugin and returns the raw response pointer.
func (h *host) callPtr(t *check, hook uint32, raw string) uint32 {
	t.Helper()
	ptr, err := h.alloc.Call(h.ctx, uint64(len(raw)))
	if err != nil || len(ptr) == 0 {
		t.Fatalf("kp_alloc failed: %v", err)
	}
	addr := uint32(ptr[0])
	if !h.mod.Memory().Write(addr, []byte(raw)) {
		t.Fatalf("memory write failed")
	}
	res, err := h.dispatch.Call(h.ctx, uint64(hook), uint64(addr), uint64(len(raw)))
	if err != nil || len(res) == 0 {
		t.Fatalf("kp_dispatch failed: %v", err)
	}
	return uint32(res[0])
}

// extractLD pulls the JSON-LD document out of the html and parses it.
func extractLD(t *check, html string) map[string]any {
	t.Helper()
	const open = `<script type="application/ld+json">`
	i := strings.Index(html, open)
	if i < 0 {
		t.Fatalf("no JSON-LD script tag in %q", html)
	}
	rest := html[i+len(open):]
	j := strings.LastIndex(rest, "</script>")
	if j < 0 {
		t.Fatalf("unterminated JSON-LD script in %q", html)
	}
	doc := rest[:j]
	if !json.Valid([]byte(doc)) {
		t.Fatalf("JSON-LD is not valid JSON: %s", doc)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(doc), &out); err != nil {
		t.Fatalf("JSON-LD unmarshal: %v", err)
	}
	return out
}

// scanNames reads the import (id 2) and export (id 7) sections straight out of
// the wasm binary. wazero's own definition metadata is not populated for
// modules built by the Go toolchain, so this is the ground truth for "which
// symbols does the .wasm actually expose".
func scanNames(src []byte) (imports, exports []string) {
	if len(src) < 8 || string(src[:4]) != "\x00asm" {
		return nil, nil
	}
	p := 8
	uleb := func() uint64 {
		var v uint64
		var shift uint
		for p < len(src) {
			b := src[p]
			p++
			v |= uint64(b&0x7f) << shift
			if b&0x80 == 0 {
				break
			}
			shift += 7
		}
		return v
	}
	str := func() string {
		n := uleb()
		if p+int(n) > len(src) {
			p = len(src)
			return ""
		}
		s := string(src[p : p+int(n)])
		p += int(n)
		return s
	}
	skipLimits := func() {
		flags := src[p]
		p++
		uleb()
		if flags&1 != 0 {
			uleb()
		}
	}
	for p < len(src) {
		id := src[p]
		p++
		size := uleb()
		end := p + int(size)
		if end > len(src) {
			break
		}
		switch id {
		case 2:
			for i := uleb(); i > 0; i-- {
				modName, field := str(), str()
				kind := src[p]
				p++
				switch kind {
				case 0: // function
					uleb()
					imports = append(imports, modName+"."+field)
				case 1: // table
					p++
					skipLimits()
				case 2: // memory
					skipLimits()
					imports = append(imports, modName+"."+field)
				case 3: // global
					p += 2
				}
			}
		case 7:
			for i := uleb(); i > 0; i-- {
				name := str()
				p++ // kind
				uleb()
				exports = append(exports, name)
			}
		}
		p = end
	}
	return imports, exports
}

func summarizeImports(imports []string) string {
	if len(imports) == 0 {
		return "none"
	}
	count := map[string]int{}
	var order []string
	for _, n := range imports {
		mod := n
		if i := strings.IndexByte(n, '.'); i >= 0 {
			mod = n[:i]
		}
		if _, seen := count[mod]; !seen {
			order = append(order, mod)
		}
		count[mod]++
	}
	parts := make([]string, 0, len(order))
	for _, mod := range order {
		parts = append(parts, fmt.Sprintf("%s.* ×%d", mod, count[mod]))
	}
	return strings.Join(parts, ", ")
}

func containsStr(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func mustContain(t *check, s, sub string) {
	t.Helper()
	if !strings.Contains(s, sub) {
		t.Fatalf("%q not found in %.400s", sub, s)
	}
}

// check is a tiny stand-in for testing.T: the probe runs as a normal program,
// so a failed assertion must exit non-zero instead of using a test runner.
type check struct{}

func (check) Helper() {}

func (check) Fatalf(format string, args ...any) { fatalf(format, args...) }

func fatalIf(err error, what string) {
	if err != nil {
		fatalf("%s: %v", what, err)
	}
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}
