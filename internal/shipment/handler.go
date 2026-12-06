package shipment

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"

	"github.com/gofiber/fiber/v2"
)

type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) Register(r fiber.Router) {
	r.Post("/shipments", h.create)
	r.Get("/shipments", h.list)
	r.Get("/shipments/:id", h.get)
	r.Post("/shipments/:id/status", h.updateStatus)
	r.Post("/shipments/:id/assign", h.assign)
}

func (h *Handler) create(c *fiber.Ctx) error {
	var in CreateInput
	if err := decodeJSON(c, &in); err != nil {
		return err
	}
	s, replayed, err := h.svc.Create(c.UserContext(), in, c.Get("Idempotency-Key"))
	if err != nil {
		return err
	}
	if replayed {
		c.Set("Idempotent-Replayed", "true")
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"data": s})
}

func (h *Handler) list(c *fiber.Ctx) error {
	f := ListFilter{Status: Status(c.Query("status"))}
	var err error
	if f.Page, err = queryInt(c, "page"); err != nil {
		return err
	}
	if f.Limit, err = queryInt(c, "limit"); err != nil {
		return err
	}
	list, used, total, err := h.svc.List(c.UserContext(), f)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"data": list, "meta": fiber.Map{"page": used.Page, "limit": used.Limit, "total": total}})
}

func (h *Handler) get(c *fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	s, err := h.svc.Get(c.UserContext(), id)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"data": s})
}

func (h *Handler) updateStatus(c *fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	var in StatusInput
	if err := decodeJSON(c, &in); err != nil {
		return err
	}
	s, err := h.svc.UpdateStatus(c.UserContext(), id, in)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"data": s})
}

func (h *Handler) assign(c *fiber.Ctx) error {
	id, err := pathID(c)
	if err != nil {
		return err
	}
	var in AssignInput
	if err := decodeJSON(c, &in); err != nil {
		return err
	}
	s, err := h.svc.Assign(c.UserContext(), id, in)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"data": s})
}

// decodeJSON rejects unknown fields, so a typo such as "weight" instead of "weight_kg" is a 400, not a silent 0.
func decodeJSON(c *fiber.Ctx, v any) error {
	dec := json.NewDecoder(bytes.NewReader(c.Body()))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return invalid("request body must be valid JSON with the documented fields: %v", err)
	}
	return nil
}

func pathID(c *fiber.Ctx) (int64, error) {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, invalid("id must be a positive number")
	}
	return id, nil
}

func queryInt(c *fiber.Ctx, name string) (int, error) {
	raw := c.Query(name)
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, invalid("%s must be a number", name)
	}
	return n, nil
}

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ErrorHandler turns every error a handler returns into {"error": {"code", "message"}}.
// Unexpected errors are logged and hidden from the client.
func ErrorHandler(c *fiber.Ctx, err error) error {
	status, code := statusFor(err)
	msg := err.Error()
	if status == fiber.StatusInternalServerError {
		slog.Error("request failed", "method", c.Method(), "path", c.Path(), "error", err)
		msg = "internal server error"
	}
	return c.Status(status).JSON(fiber.Map{"error": errorBody{Code: code, Message: msg}})
}

func statusFor(err error) (int, string) {
	var fe *fiber.Error
	switch {
	case errors.Is(err, ErrInvalidInput):
		return fiber.StatusBadRequest, "invalid_input"
	case errors.Is(err, ErrNotFound):
		return fiber.StatusNotFound, "shipment_not_found"
	case errors.Is(err, ErrDriverNotFound):
		return fiber.StatusUnprocessableEntity, "driver_not_found"
	case errors.Is(err, ErrIdempotencyMismatch):
		return fiber.StatusUnprocessableEntity, "idempotency_key_reused"
	case errors.Is(err, ErrInvalidTransition):
		return fiber.StatusConflict, "invalid_transition"
	case errors.Is(err, ErrDriverRequired):
		return fiber.StatusConflict, "driver_required"
	case errors.Is(err, ErrNotAssignable):
		return fiber.StatusConflict, "not_assignable"
	case errors.Is(err, ErrDriverFull):
		return fiber.StatusConflict, "driver_at_capacity"
	case errors.As(err, &fe): // Fiber's own errors, e.g. unknown route (404) or wrong method (405)
		return fe.Code, fmt.Sprintf("http_%d", fe.Code)
	default:
		return fiber.StatusInternalServerError, "internal_error"
	}
}
