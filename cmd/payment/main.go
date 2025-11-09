package main

import (
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"

	"saga-go/internal/common"
)

type authorizeReq struct {
	OrderID string `json:"order_id"`
	Amount  int64  `json:"amount"`
}
type authorizeResp struct {
	PaymentID string `json:"payment_id"`
	Status    string `json:"status"` // AUTHORIZED
}
type cancelReq struct {
	OrderID string `json:"order_id"`
}
type cancelResp struct {
	Status string `json:"status"` // CANCELED
}

var (
	mu         sync.Mutex
	authorized = map[string]string{} // idemKey -> payment_id
	canceled   = map[string]bool{}
)

func failRequested(r *http.Request) bool {
	return r.Header.Get("X-Fail-Stage") == "payment"
}

func paymentAuthorize(w http.ResponseWriter, r *http.Request) {
	if failRequested(r) {
		http.Error(w, "payment forced failure", http.StatusConflict)
		return
	}

	var req authorizeReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}

	key := r.Header.Get("X-Idempotency-Key")
	if key == "" { key = req.OrderID }

	mu.Lock()
	defer mu.Unlock()

	if pid, ok := authorized[key]; ok {
		_ = json.NewEncoder(w).Encode(authorizeResp{PaymentID: pid, Status: "AUTHORIZED"})
		return
	}

	pid := "pay_" + req.OrderID
	authorized[key] = pid
	_ = json.NewEncoder(w).Encode(authorizeResp{PaymentID: pid, Status: "AUTHORIZED"})
}

func paymentCancel(w http.ResponseWriter, r *http.Request) {
	var req cancelReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	mu.Lock()
	canceled[req.OrderID] = true
	mu.Unlock()
	_ = json.NewEncoder(w).Encode(cancelResp{Status: "CANCELED"})
}

func health(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/payment/health", health)
	mux.HandleFunc("/payment/authorize", paymentAuthorize)
	mux.HandleFunc("/payment/cancel", paymentCancel)

	common.Serve(":8080", mux)
	log.Printf("payment ready %s", time.Now())
	select {}
}
