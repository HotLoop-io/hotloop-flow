package api

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"

	"github.com/HotLoop-io/hotloop-flow/internal/vi"
)

// handleImportVI reads a LabVIEW VI and answers what it holds and the flow file
// that carries it, with every part of the VI that did not come across. It reads
// and computes only: nothing is saved or deployed, and the editor shows the list
// before it adds anything. The body is {name, data} with the file base64.
func (s *Server) handleImportVI(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, vi.MaxFile*2))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "the VI is too large")
		return
	}
	type file struct {
		Name string `json:"name"`
		Data string `json:"data"`
	}
	var req struct {
		file
		// Files are VIs that belong together: the one nothing else calls is imported, the others run as the VIs it calls.
		Files []file `json:"files"`
	}
	if err := json.Unmarshal(body, &req); err != nil || (req.Data == "" && len(req.Files) == 0) {
		writeError(w, http.StatusBadRequest, "send {\"name\": the file's name, \"data\": the VI, base64}, or {\"files\": [{name, data}, ...]} for VIs that call each other")
		return
	}
	if req.Data != "" {
		req.Files = append(req.Files, req.file)
	}
	set := map[string][]byte{}
	for _, f := range req.Files {
		raw, err := base64.StdEncoding.DecodeString(f.Data)
		if err != nil || f.Name == "" {
			writeError(w, http.StatusBadRequest, "every file needs a name and its data in base64")
			return
		}
		set[f.Name] = raw
	}
	in, err := vi.ReadSet(set)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"info": in, "flows": in.Flows(), "unmapped": in.Unmapped()})
}
