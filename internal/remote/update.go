package remote

import (
	"net/http"

	"github.com/chomosuke9/wazzapclients/internal/remote/wire"
)

// updates are what POST /v1/update/{what} can ask for (Control.Update).
var updates = map[string]bool{"check": true, "install": true, "restart": true, "auto": true, "manual": true}

// update answers where the update of the app here stands, once it did what
// was asked.
func (s *Server) update(w http.ResponseWriter, r *http.Request) {
	what := r.PathValue("what")
	if what != "" && !updates[what] {
		fail(w, http.StatusNotFound, "the version there can't do that")
		return
	}
	var u wire.Update
	if err := s.do(func() { u = s.o.Control.Update(what) }); err != nil {
		fail(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	answer(w, r, http.StatusOK, u)
}
