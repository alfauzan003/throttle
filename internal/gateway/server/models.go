package server

import "net/http"

type modelsResponse struct {
	Object string      `json:"object"`
	Data   []modelItem `json:"data"`
}

type modelItem struct {
	ID     string `json:"id"`
	Object string `json:"object"`
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	if s.Registry == nil {
		writeJSON(w, http.StatusOK, modelsResponse{Object: "list", Data: nil})
		return
	}

	models := s.Registry.Models()
	data := make([]modelItem, 0, len(models))
	for _, model := range models {
		data = append(data, modelItem{ID: model, Object: "model"})
	}

	writeJSON(w, http.StatusOK, modelsResponse{
		Object: "list",
		Data:   data,
	})
}
