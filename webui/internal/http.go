package internal

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
)

func WriteJSON(w http.ResponseWriter, status int, v interface{}) {
	SecurityHeaders(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func WriteError(w http.ResponseWriter, status int, msg string) {
	SecurityHeaders(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func ReadJSON(r *http.Request, v interface{}, max int64) error {
	if max <= 0 {
		max = 1 << 20
	}
	body := io.LimitReader(r.Body, max+1)
	data, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	if int64(len(data)) > max {
		return errors.New("request body too large")
	}
	if len(data) == 0 {
		return errors.New("empty request body")
	}
	return json.Unmarshal(data, v)
}

func SecurityHeadersOnly(w http.ResponseWriter) {
	SecurityHeaders(w)
}

// ServeEmbedded serves files from fsys, falling back to index for SPA routes.
// Static assets are always reachable; callers decide whether "/" requires auth.
func ServeEmbedded(w http.ResponseWriter, r *http.Request, fsys fs.FS, root, index string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" || name == "." {
		name = index
	}
	if root != "" {
		name = path.Join(root, name)
	}
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		if name == index {
			WriteError(w, http.StatusNotFound, "not found")
			return
		}
		// hash routes share the same index.html
		data, err = fs.ReadFile(fsys, path.Join(root, index))
		if err != nil {
			WriteError(w, http.StatusNotFound, "not found")
			return
		}
		name = index
	}
	if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if strings.HasSuffix(name, ".js") {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	}
	SecurityHeaders(w)
	_, _ = w.Write(data)
}
