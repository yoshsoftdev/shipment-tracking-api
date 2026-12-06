package review

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

// Handler berisi dependensi untuk endpoint shipment.
//
// PR description: "Tambah endpoint assign driver + list shipment dengan nama driver.
// Sudah dites manual, jalan lancar."
type Handler struct {
	DB *sql.DB
}

type shipmentView struct {
	ID         int64  `json:"id"`
	Status     string `json:"status"`
	DriverID   int64  `json:"driver_id"`
	DriverName string `json:"driver_name"`
}

// GET /shipments?status=created
func (h *Handler) ListShipments(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")

	query := "SELECT id, status, driver_id FROM shipments"
	if status != "" {
		query += " WHERE status = '" + status + "'"
	}

	rows, err := h.DB.Query(query)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	var result []shipmentView
	for rows.Next() {
		var s shipmentView
		if err := rows.Scan(&s.ID, &s.Status, &s.DriverID); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		// ambil nama driver
		h.DB.QueryRow("SELECT name FROM drivers WHERE id = $1", s.DriverID).Scan(&s.DriverName)
		result = append(result, s)
	}

	json.NewEncoder(w).Encode(result)
}

// POST /shipments/{id}/assign?driver_id=7
func (h *Handler) AssignDriver(w http.ResponseWriter, r *http.Request) {
	shipmentID, _ := strconv.ParseInt(r.URL.Query().Get("shipment_id"), 10, 64)
	driverID, _ := strconv.ParseInt(r.URL.Query().Get("driver_id"), 10, 64)

	// cek kapasitas driver (maks 5 shipment aktif)
	var active int
	err := h.DB.QueryRow(
		"SELECT COUNT(*) FROM shipments WHERE driver_id = $1 AND status IN ('created','picked_up','in_transit')",
		driverID,
	).Scan(&active)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if active >= 5 {
		http.Error(w, "driver penuh", http.StatusBadRequest)
		return
	}

	tx, err := h.DB.Begin()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	_, err = tx.Exec("UPDATE shipments SET driver_id = $1 WHERE id = $2", driverID, shipmentID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	_, err = tx.Exec(
		"INSERT INTO shipment_events (shipment_id, note) VALUES ($1, $2)",
		shipmentID, fmt.Sprintf("assigned to driver %d", driverID),
	)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	tx.Commit()
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("ok"))
}
