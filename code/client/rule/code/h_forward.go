package code

import (
	"net/http"
	"strings"

	"github.com/gorilla/websocket"
	"org.mutantcat.chickreomte/code/client/conn"
)

// Forward forward code-server requests
func (code *Code) Forward(conn *conn.Conn, w http.ResponseWriter, r *http.Request) {
	srcPath := r.URL.Path
	srcQuery := r.URL.Query()
	name := strings.TrimPrefix(r.URL.Path, "/forward/")
	end := strings.Index(name, "/")
	if end <= 0 || !strings.HasPrefix(r.URL.Path, "/forward/") {
		http.Error(w, "invalid workspace path", http.StatusBadRequest)
		return
	}
	name = name[:end]

	r.URL.Path = strings.TrimPrefix(r.URL.Path, "/forward/"+name)
	if len(r.URL.Path) == 0 {
		r.URL.Path = "/"
	}

	var id string

	const argName = "chickreomte_connection_id"

	id = srcQuery.Get(argName)
	if id == "" {
		cookie, err := r.Cookie("__CHICKREOMTE_CONNECTION_ID__")
		if err != nil || cookie.Value == "" {
			http.Error(w, "workspace session required", http.StatusUnauthorized)
			return
		}
		id = cookie.Value
	}

	if r.URL.Path == "/" && len(r.FormValue(argName)) == 0 {
		srcQuery.Set(argName, id)
		http.Redirect(w, r, srcPath+"?"+srcQuery.Encode(), http.StatusTemporaryRedirect)
		return
	}

	code.RLock()
	workspace := code.workspace[id]
	code.RUnlock()

	if workspace == nil {
		http.NotFound(w, r)
		return
	}

	if code.isWebsocket(r) {
		code.handleWebsocket(workspace, w, r)
	} else {
		code.handleRequest(conn, workspace, w, r)
	}
}

func connectionCookie(r *http.Request, id string) *http.Cookie {
	return &http.Cookie{
		Name:     "__CHICKREOMTE_CONNECTION_ID__",
		Value:    id,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		// Direct local HTTP is supported; do not trust arbitrary forwarded headers.
		Secure: r.TLS != nil,
	}
}

func (code *Code) isWebsocket(r *http.Request) bool {
	return websocket.IsWebSocketUpgrade(r)
}
