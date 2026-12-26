//go:build wasip1

// Command seo-jsonld is a Kernpad WASM plugin that emits schema.org JSON-LD
// structured data into the document <head>.
//
// It follows the Kernpad plugin ABI used by internal/plugin/manager.go:
//
//	kp_alloc(n uint32) uint32                     // writable scratch for n bytes
//	kp_dispatch(hook, ptr, n uint32) uint32        // JSON in, [len][json] out
//
// The host writes the request JSON at the address returned by kp_alloc, calls
// kp_dispatch with a hook id, then reads a uint32 little-endian length from the
// returned address followed by that many bytes of JSON. A return value of 0
// means "no output". Responses are capped at 4 MiB by the host.
//
// Only the standard library is used.
package main

import (
	"encoding/binary"
	"encoding/json"
	"strings"
	"unsafe"
)

const (
	// bufSize is the single scratch buffer shared by kp_alloc and the response
	// channel. The host's request payloads are small (a slot name plus page
	// metadata), so 1 MiB is far more than enough and keeps the module small.
	bufSize = 1 << 20
	// maxResponse mirrors the host's 4 MiB limit on kp_dispatch output.
	maxResponse = 4 << 20

	// hook ids, copied from knownHooks in internal/plugin/manager.go.
	hookFilterContentHTML = 1 // "filter.content_html"
	hookSlotRender        = 2 // "slot.render"
	hookAfterSave         = 3 // "action.after_save"
	hookAfterPublish      = 4 // "action.after_publish"
)

// buf is a fixed global array. Go's garbage collector is non-moving and the
// array lives in the module's data segment, so its address is stable for the
// lifetime of the instance: pointers we hand to the host stay valid, and the
// host can write the request into it before calling kp_dispatch.
var buf [bufSize]byte

func bufBase() uint32 { return uint32(uintptr(unsafe.Pointer(&buf[0]))) }

// kp_alloc returns the address of the shared scratch buffer. The request JSON
// is written there by the host, and kp_dispatch later overwrites it with the
// response (the request has already been decoded by then).
//
//go:wasmexport kp_alloc
func kpAlloc(n uint32) uint32 {
	if n == 0 || n > bufSize {
		return 0
	}
	return bufBase()
}

// kp_dispatch decodes the host's JSON request, renders a response and returns
// the address of [uint32 LE length][JSON]. It returns 0 to signal "no output",
// which the host treats as an empty result.
//
//go:wasmexport kp_dispatch
func kpDispatch(hook, ptr, n uint32) uint32 {
	if n == 0 || n > bufSize {
		return 0
	}
	base := uintptr(unsafe.Pointer(&buf[0]))
	p := uintptr(ptr)
	// The host always passes back the pointer it got from kp_alloc; reject
	// anything outside the buffer instead of trusting it blindly.
	if p < base || p+uintptr(n) > base+bufSize {
		return 0
	}
	raw := unsafe.Slice(&buf[p-base], n)

	var req request
	if err := json.Unmarshal(raw, &req); err != nil {
		return 0
	}

	switch hook {
	case hookSlotRender:
		// Always answer with a valid {"html":...} object for slot.render:
		// empty html for every slot except <head>.
		return writeResponse(renderSlot(&req))
	default:
		// after.save / after.publish / filter.content_html are not implemented
		// by this plugin; returning 0 keeps the host's fault counter at zero.
		return 0
	}
}

// request mirrors the payload documented for slot.render. The current host
// sends only {"slot":"..."}; page is optional and treated as empty when absent.
type request struct {
	Slot string   `json:"slot"`
	Page pageInfo `json:"page"`
}

// pageInfo is the page metadata the host may attach to a render request.
type pageInfo struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Type        string `json:"type"`
	Description string `json:"description"`
	Published   string `json:"published"`
	Author      string `json:"author"`
	Site        string `json:"site"`
}

// renderSlot returns the JSON-LD <script> tag for the head slot, or "".
func renderSlot(req *request) string {
	if req.Slot != "head" {
		return ""
	}
	page := &req.Page
	if strings.TrimSpace(page.URL) == "" {
		return ""
	}
	return "<script type=\"application/ld+json\">" + buildJSONLD(page) + "</script>"
}

// schemaNode is the JSON-LD document. Field order is fixed to match the
// documented sample output. encoding/json (with HTML escaping left on) turns
// `<` into `\u003c`, so a title containing </script> cannot break out of the
// inline <script> element, and quotes/backslashes are escaped as well.
type schemaNode struct {
	Context       string      `json:"@context"`
	Type          string      `json:"@type"`
	Headline      string      `json:"headline"`
	URL           string      `json:"url"`
	DatePublished string      `json:"datePublished,omitempty"`
	Description   string      `json:"description,omitempty"`
	Author        *schemaRole `json:"author,omitempty"`
	Publisher     *schemaRole `json:"publisher,omitempty"`
}

type schemaRole struct {
	Type string `json:"@type"`
	Name string `json:"name"`
}

func buildJSONLD(page *pageInfo) string {
	node := schemaNode{
		Context:  "https://schema.org",
		Type:     schemaType(page.Type),
		Headline: page.Title,
		URL:      page.URL,
	}
	if page.Published != "" {
		node.DatePublished = page.Published
	}
	if page.Description != "" {
		node.Description = page.Description
	}
	if page.Author != "" {
		node.Author = &schemaRole{Type: "Person", Name: page.Author}
	}
	if page.Site != "" {
		node.Publisher = &schemaRole{Type: "Organization", Name: page.Site}
	}
	// encoding/json cannot fail for this shape (all strings/pointers).
	out, err := json.Marshal(node)
	if err != nil {
		return ""
	}
	return string(out)
}

// schemaType maps Kernpad content types onto schema.org types.
func schemaType(kind string) string {
	switch kind {
	case "page":
		return "WebPage"
	case "post":
		return "Article"
	default:
		// Anything else (missing type, future content kinds) is treated as an
		// article, which is the strictest valid description of a page body.
		return "Article"
	}
}

// writeResponse encodes {"html": html} into buf as [uint32 LE length][JSON] and
// returns its address, or 0 when the response would not fit.
func writeResponse(html string) uint32 {
	payload, err := json.Marshal(struct {
		HTML string `json:"html"`
	}{HTML: html})
	if err != nil {
		return 0
	}
	if len(payload) > maxResponse || len(payload)+4 > bufSize {
		return 0
	}
	binary.LittleEndian.PutUint32(buf[:4], uint32(len(payload)))
	copy(buf[4:], payload)
	return bufBase()
}

// main exists because a Go main package requires it. The host never calls
// _start: it instantiates with wazero's WithStartFunctions() (no start
// functions) and only invokes the two exported ABI functions.
func main() {}
