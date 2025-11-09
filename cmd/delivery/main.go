package main

import (
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"

	"saga-go/internal/common"
)

type scheduleReq struct {
	OrderID string `json:"order_id"`
	Slot    string `json:"slot"`
}
type scheduleResp struct {
	BookingID string `json:"booking_id"`
	Status    string `json:"status"` // BOOKED
}
type cancelReq struct {
	OrderID string `json:"order_id"`
}
type cancelResp struct {
	Status string `json:"status"` // CANCELED
}

var (
	mu     sync.Mutex
	booked = map[string]string{} // idemKey -> booking_id
	cxl    = map[string]bool{}
)

func failRequested(r *http.Request) bool {
	return r.Header.Get("X-Fail-Stage") == "delivery"
}

func schedule(w http.ResponseWriter, r *http.Request) {
	if failRequested(r) {
		http.Error(w, "delivery forced failure", http.StatusConflict)
		return
	}
	var req scheduleReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	key := r.Header.Get("X-Idempotency-Key")
	if key == "" { key = req.OrderID }

	mu.Lock()
	defer mu.Unlock()
	if bid, ok := booked[key]; ok {
		_ = json.NewEncoder(w).Encode(scheduleResp{BookingID: bid, Status: "BOOKED"})
		return
	}
	bid := "book_" + req.OrderID
	booked[key] = bid
	_ = json.NewEncoder(w).Encode(scheduleResp{BookingID: bid, Status: "BOOKED"})
}

func cancel(w http.ResponseWriter, r *http.Request) {
	var req cancelReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	mu.Lock()
	cxl[req.OrderID] = true
	mu.Unlock()
	_ = json.NewEncoder(w).Encode(cancelResp{Status: "CANCELED"})
}

func health(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/delivery/health", health)
	mux.HandleFunc("/delivery/schedule", schedule)
	mux.HandleFunc("/delivery/cancel", cancel)

	common.Serve(":8080", mux)
	log.Printf("delivery ready %s", time.Now())
	select {}
}
