package code

import (
	"encoding/json"
	"errors"
	"net/http"

	"org.mutantcat.chickreomte/code/client/conn"
)

// New new code-server workspace
func (code *Code) New(conn *conn.Conn, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id, err := code.new(r.Context(), conn)
	if err != nil {
		status := requestErrorStatus(err)
		if errors.Is(err, errTooManyWorkspaces) {
			status = http.StatusServiceUnavailable
		}
		http.Error(w, err.Error(), status)
		return
	}
	http.SetCookie(w, connectionCookie(r, id))
	writeNewWorkspaceResponse(w, code.cfg.Name, id)
}

func writeNewWorkspaceResponse(w http.ResponseWriter, name, id string) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(struct {
		Name string `json:"name"`
		ID   string `json:"id"`
	}{Name: name, ID: id})
}
