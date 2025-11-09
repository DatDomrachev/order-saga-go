package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"saga-go/internal/common"
)

type OrderState string

const (
	StatePending   OrderState = "PENDING"
	StateConfirmed OrderState = "CONFIRMED"
	StateRejected  OrderState = "REJECTED"
)

type Order struct {
	ID     string     `json:"order_id"`
	State  OrderState `json:"state"`
	Reason string     `json:"reason,omitempty"`
}

type CreateReq struct {
	Items      []map[string]any `json:"items"`
	Amount     int64            `json:"amount"`
	Slot       string           `json:"slot"`
	CustomerID string           `json:"customer_id"`
}

type createResp struct {
	OrderID string     `json:"order_id"`
	State   OrderState `json:"state"`
}

var (
	mu     sync.Mutex
	orders = map[string]*Order{} // order_id -> order

	baseURL = getenv("BASE_URL", "http://localhost:8080")
	client  = &http.Client{Timeout: 5 * time.Second}
)

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" { return v }
	return def
}

func postJSON(ctx context.Context, url string, headers map[string]string, body any, out any) (int, error) {
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers { req.Header.Set(k, v) }
	resp, err := client.Do(req)
	if err != nil { return 0, err }
	defer resp.Body.Close()
	if out != nil { _ = json.NewDecoder(resp.Body).Decode(out) }
	if resp.StatusCode >= 300 { return resp.StatusCode, errors.New(resp.Status) }
	return resp.StatusCode, nil
}

func getOrder(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Path[len("/order/"):]
	mu.Lock(); defer mu.Unlock()
	if o, ok := orders[id]; ok {
		_ = json.NewEncoder(w).Encode(o); return
	}
	http.Error(w, "not found", http.StatusNotFound)
}

func health(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func create(w http.ResponseWriter, r *http.Request) {
	var req CreateReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest); return
	}

	orderID := time.Now().UTC().Format("20060102T150405.000000000")
	failStage := r.Header.Get("X-Fail-Stage")
	idemKey := r.Header.Get("X-Idempotency-Key"); if idemKey == "" { idemKey = orderID }

	mu.Lock()
	if _, exists := orders[orderID]; exists {
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(createResp{OrderID: orderID, State: StatePending}); return
	}
	orders[orderID] = &Order{ID: orderID, State: StatePending}
	mu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second); defer cancel()

	headers := map[string]string{"X-Idempotency-Key": idemKey}
	if failStage != "" { headers["X-Fail-Stage"] = failStage }

	// 1) Payment.authorize
	{
		body := map[string]any{"order_id": orderID, "amount": req.Amount}
		var out map[string]any
		if _, err := postJSON(ctx, baseURL+"/payment/authorize", headers, body, &out); err != nil {
			failOrder(orderID, "payment authorize failed: "+err.Error())
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(createResp{OrderID: orderID, State: StatePending}); return
		}
	}

	// 2) Warehouse.reserve
	{
		body := map[string]any{"order_id": orderID, "items": req.Items}
		var out map[string]any
		if _, err := postJSON(ctx, baseURL+"/warehouse/reserve", headers, body, &out); err != nil {
			_, _ = postJSON(ctx, baseURL+"/payment/cancel", nil, map[string]any{"order_id": orderID}, nil)
			failOrder(orderID, "warehouse reserve failed: "+err.Error())
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(createResp{OrderID: orderID, State: StatePending}); return
		}
	}

	// 3) Delivery.schedule
	{
		body := map[string]any{"order_id": orderID, "slot": req.Slot}
		var out map[string]any
		if _, err := postJSON(ctx, baseURL+"/delivery/schedule", headers, body, &out); err != nil {
			_, _ = postJSON(ctx, baseURL+"/warehouse/release", nil, map[string]any{"order_id": orderID}, nil)
			_, _ = postJSON(ctx, baseURL+"/payment/cancel", nil, map[string]any{"order_id": orderID}, nil)
			failOrder(orderID, "delivery schedule failed: "+err.Error())
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(createResp{OrderID: orderID, State: StatePending}); return
		}
	}

	mu.Lock()
	if o := orders[orderID]; o != nil { o.State = StateConfirmed }
	mu.Unlock()

	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(createResp{OrderID: orderID, State: StatePending})
}

func failOrder(orderID, reason string) {
	mu.Lock(); defer mu.Unlock()
	if o := orders[orderID]; o != nil { o.State = StateRejected; o.Reason = reason }
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/order/health", health)
	mux.HandleFunc("/order/create", create)
	mux.HandleFunc("/order/", getOrder) // GET /order/{id}

	common.Serve(":8080", mux)
	log.Printf("order ready (BASE_URL=%s)", baseURL)
	select {}
}
