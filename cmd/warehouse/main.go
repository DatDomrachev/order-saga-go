package main

import (
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"

	"saga-go/internal/common"
)

type reserveReq struct {
	OrderID string        `json:"order_id"`
	Items   []interface{} `json:"items"`
}
type reserveResp struct {
	ReservationID string `json:"reservation_id"`
	Status        string `json:"status"` // RESERVED
}
type releaseReq struct {
	OrderID string `json:"order_id"`
}
type releaseResp struct {
	Status string `json:"status"` // RELEASED
}

var (
	mu       sync.Mutex
	reserved = map[string]string{} // idemKey -> reservation_id
	released = map[string]bool{}
)

func failRequested(r *http.Request) bool {
	return r.Header.Get("X-Fail-Stage") == "warehouse"
}

func reserve(w http.ResponseWriter, r *http.Request) {
	if failRequested(r) {
		http.Error(w, "warehouse forced failure", http.StatusConflict)
		return
	}
	var req reserveReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	key := r.Header.Get("X-Idempotency-Key")
	if key == "" { key = req.OrderID }

	mu.Lock()
	defer mu.Unlock()
	if rid, ok := reserved[key]; ok {
		_ = json.NewEncoder(w).Encode(reserveResp{ReservationID: rid, Status: "RESERVED"})
		return
	}
	rid := "res_" + req.OrderID
	reserved[key] = rid
	_ = json.NewEncoder(w).Encode(reserveResp{ReservationID: rid, Status: "RESERVED"})
}

func release(w http.ResponseWriter, r *http.Request) {
	var req releaseReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	mu.Lock()
	released[req.OrderID] = true
	mu.Unlock()
	_ = json.NewEncoder(w).Encode(releaseResp{Status: "RELEASED"})
}

func health(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/warehouse/health", health)
	mux.HandleFunc("/warehouse/reserve", reserve)
	mux.HandleFunc("/warehouse/release", release)

	common.Serve(":8080", mux)
	log.Printf("warehouse ready %s", time.Now())
	select {}
}
