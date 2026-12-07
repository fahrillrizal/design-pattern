package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"warehouse-wms/warehouse"
)

type Handler struct {
	wh      *warehouse.Warehouse
	metrics *warehouse.MetricsObserver
}

func NewHandler(wh *warehouse.Warehouse, metrics *warehouse.MetricsObserver) *Handler {
	return &Handler{wh: wh, metrics: metrics}
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/stock-in", h.StockIn)
	mux.HandleFunc("POST /api/v1/stock-out", h.StockOut)
	mux.HandleFunc("POST /api/v1/scan-expiring", h.ScanExpiring)
	mux.HandleFunc("PUT /api/v1/min-stock", h.SetMinStock)
	mux.HandleFunc("GET /api/v1/metrics", h.Metrics)
}

type StockInRequest struct {
	BatchID   string     `json:"batch_id" example:"BATCH-001"`
	SKU       string     `json:"sku" example:"SKU-001"`
	Quantity  int        `json:"quantity" example:"100"`
	ExpiredAt *time.Time `json:"expired_at,omitempty" example:"2026-12-31T00:00:00Z"`
}

type StockInResponse struct {
	SKU       string `json:"sku" example:"SKU-001"`
	Remaining int    `json:"remaining" example:"100"`
}

type MinStockRequest struct {
	SKU      string `json:"sku" example:"SKU-001"`
	MinStock int    `json:"min_stock" example:"10"`
}

type ScanExpiringResponse struct {
	Found int `json:"found" example:"2"`
}

type ErrorResponse struct {
	Error string `json:"error" example:"insufficient usable stock"`
}

// StockIn godoc
// @Summary      Tambah stok (batch baru)
// @Tags         warehouse
// @Accept       json
// @Produce      json
// @Param        request  body      StockInRequest  true  "Batch masuk"
// @Success      201      {object}  StockInResponse
// @Failure      400      {object}  ErrorResponse
// @Failure      500      {object}  ErrorResponse
// @Router       /stock-in [post]
func (h *Handler) StockIn(w http.ResponseWriter, r *http.Request) {
	var req StockInRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	batch := warehouse.ItemBatch{BatchID: req.BatchID, SKU: req.SKU, Quantity: req.Quantity}
	if req.ExpiredAt != nil {
		batch.ExpiredAt = *req.ExpiredAt
	}
	remaining, err := h.wh.StockIn(r.Context(), batch)
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, StockInResponse{SKU: req.SKU, Remaining: remaining})
}

// StockOut godoc
// @Summary      Keluarkan stok + hitung ongkir
// @Description  Memilih batch memakai strategi fifo/fefo/lifo dan menghitung ongkir regular/express/cargo
// @Tags         warehouse
// @Accept       json
// @Produce      json
// @Param        request  body      warehouse.StockOutParams  true  "Permintaan keluar barang"
// @Success      200      {object}  warehouse.StockOutResult
// @Failure      400      {object}  ErrorResponse
// @Failure      409      {object}  ErrorResponse
// @Failure      500      {object}  ErrorResponse
// @Router       /stock-out [post]
func (h *Handler) StockOut(w http.ResponseWriter, r *http.Request) {
	var p warehouse.StockOutParams
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	result, err := h.wh.StockOut(r.Context(), p)
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// ScanExpiring godoc
// @Summary      Scan batch hampir kadaluarsa
// @Tags         warehouse
// @Produce      json
// @Param        days  query     int  false  "Jendela hari ke depan"  default(7)
// @Success      200   {object}  ScanExpiringResponse
// @Failure      400   {object}  ErrorResponse
// @Failure      500   {object}  ErrorResponse
// @Router       /scan-expiring [post]
func (h *Handler) ScanExpiring(w http.ResponseWriter, r *http.Request) {
	days := 7
	if raw := r.URL.Query().Get("days"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, errors.New("days must be a positive integer"))
			return
		}
		days = n
	}
	found, err := h.wh.ScanExpiring(r.Context(), time.Duration(days)*24*time.Hour)
	if err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	writeJSON(w, http.StatusOK, ScanExpiringResponse{Found: found})
}

// SetMinStock godoc
// @Summary      Atur ambang minimum stok per SKU
// @Tags         warehouse
// @Accept       json
// @Produce      json
// @Param        request  body      MinStockRequest  true  "Ambang minimum"
// @Success      204
// @Failure      400  {object}  ErrorResponse
// @Failure      500  {object}  ErrorResponse
// @Router       /min-stock [put]
func (h *Handler) SetMinStock(w http.ResponseWriter, r *http.Request) {
	var req MinStockRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := h.wh.SetMinStock(r.Context(), req.SKU, req.MinStock); err != nil {
		writeError(w, statusFor(err), err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Metrics godoc
// @Summary      Snapshot dashboard & alert
// @Tags         warehouse
// @Produce      json
// @Success      200  {object}  warehouse.MetricsSnapshot
// @Router       /metrics [get]
func (h *Handler) Metrics(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.metrics.Snapshot())
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, ErrorResponse{Error: err.Error()})
}

func statusFor(err error) int {
	switch {
	case errors.Is(err, warehouse.ErrInsufficientStock):
		return http.StatusConflict
	case errors.Is(err, warehouse.ErrInvalidSKU),
		errors.Is(err, warehouse.ErrInvalidBatchID),
		errors.Is(err, warehouse.ErrInvalidQuantity),
		errors.Is(err, warehouse.ErrInvalidWeight),
		errors.Is(err, warehouse.ErrInvalidDistance),
		errors.Is(err, warehouse.ErrInvalidMinStock),
		errors.Is(err, warehouse.ErrUnknownStrategy):
		return http.StatusBadRequest
	}
	return http.StatusInternalServerError
}
