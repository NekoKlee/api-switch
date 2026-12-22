package probe

import (
	"github.com/NekoKlee/api-switch/internal/protocol"
	"context"
	"net/http"
)

func (e Engine) Reach(ctx context.Context, c protocol.ClientCapability) Layer {
	b, err := protocol.Build(c.CanonicalBaseURL, c.Protocol, c.KeepRoot)
	if err != nil {
		return Layer{Status: Unchecked}
	}
	l, _ := e.request(ctx, http.MethodHead, b.Base, c.AuthMode, "", nil)
	l.Loopback = b.Loopback
	l.URL = ""
	return l
}
