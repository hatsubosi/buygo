package handler

import (
	"context"
	"encoding/base64"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hatsubosi/buygo/api/internal/service"
)

const (
	// PreviewHeader carries the tags to the reverse proxy, base64.
	PreviewHeader = "X-Buygo-Preview"
	// previewTimeout bounds the read of one preview; deploy/site.conf sets
	// response_header_timeout 2s on the request to /preview.
	previewTimeout = 1500 * time.Millisecond
)

// Previewer gives the preview of a group buy or an event, nil when a guest
// cannot read it.
type Previewer interface {
	GroupBuy(ctx context.Context, id string) (*service.Preview, error)
	Event(ctx context.Context, id string) (*service.Preview, error)
}

// PreviewHTTPHandler answers the reverse proxy's question for the tags of a
// shared page (PV-01 to PV-06). It is outside the login interceptor, so no
// request has a caller.
type PreviewHTTPHandler struct{ previews Previewer }

// NewPreviewHTTPHandler builds it.
func NewPreviewHTTPHandler(previews Previewer) *PreviewHTTPHandler {
	return &PreviewHTTPHandler{previews: previews}
}

// Register adds the route to mux.
func (h *PreviewHTTPHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /preview/{kind}/{id}", h.preview)
}

// preview answers 204 with no body in every case; the header is set only for
// what a guest can read. An error, the deadline's too, is logged and answered
// like a thing that is not there (PV-02).
func (h *PreviewHTTPHandler) preview(w http.ResponseWriter, r *http.Request) {
	defer w.WriteHeader(http.StatusNoContent)
	var read func(context.Context, string) (*service.Preview, error)
	switch r.PathValue("kind") {
	case "g":
		read = h.previews.GroupBuy
	case "e":
		read = h.previews.Event
	default:
		return
	}
	id := r.PathValue("id")
	if checkID(id) != nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), previewTimeout)
	defer cancel()
	p, err := read(ctx, id)
	if err != nil {
		slog.Error("Preview failed", "path", r.URL.Path, "error", err)
		return
	}
	if p != nil {
		// A product's link (?p=) shows its group buy's card under its own
		// address (PV-11). The product is not looked up.
		if product := r.URL.Query().Get("p"); r.PathValue("kind") == "g" && checkID(product) == nil {
			p.PageURL += "/p/" + product
		}
		w.Header().Set(PreviewHeader, base64.StdEncoding.EncodeToString([]byte(previewTags(p))))
	}
}

// previewTags is the HTML the proxy puts into the page: meta elements only,
// every value escaped into a double-quoted attribute.
func previewTags(p *service.Preview) string {
	var b strings.Builder
	for _, tag := range [][2]string{
		{"og:title", p.Title},
		{"og:description", p.Line},
		{"og:image", p.ImageURL},
		{"og:image:type", p.ImageType},
		{"og:image:width", strconv.Itoa(p.Width)},
		{"og:image:height", strconv.Itoa(p.Height)},
		{"og:url", p.PageURL},
	} {
		fmt.Fprintf(&b, `<meta property="%s" content="%s" />`, tag[0], html.EscapeString(tag[1]))
	}
	return b.String()
}
