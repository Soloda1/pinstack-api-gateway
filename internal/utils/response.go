package utils

import (
	"encoding/json"
	"net/http"
)

type StatusResponse struct {
	Status int `json:"status" binding:"required"`
}

type Response struct {
	StatusResponse
	Data interface{} `json:"data" binding:"required"`
}

type ErrorResponse struct {
	StatusResponse
	Message string `json:"message" binding:"required"`
}

func Send(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if status == http.StatusNoContent {
		return
	}

	statusResponse := StatusResponse{Status: status}
	var response interface{} = statusResponse
	if data != nil {
		response = Response{StatusResponse: statusResponse, Data: data}
	}

	err := json.NewEncoder(w).Encode(response)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
}

func SendError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	response := ErrorResponse{
		StatusResponse: StatusResponse{Status: status},
		Message:        message,
	}

	err := json.NewEncoder(w).Encode(response)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
}
