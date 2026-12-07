package tripcommands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	domain "github.com/kodmiq/TripGo-Avito-/internal/domain/trip"
	"github.com/kodmiq/TripGo-Avito-/internal/model"
)

type command struct {
	CommandID uuid.UUID
	Create    model.CreateTrip
}

func decodeCommand(value []byte) (command, error) {
	if len(bytes.TrimSpace(value)) == 0 {
		return command{}, fmt.Errorf("command body is empty")
	}
	var raw rawCommand
	if err := json.Unmarshal(value, &raw); err != nil {
		return command{}, fmt.Errorf("command is not json: %w", err)
	}
	commandID, err := uuid.Parse(raw.CommandID)
	if err != nil || commandID == uuid.Nil {
		return command{}, &domain.ValidationError{Detail: "command_id must be a UUID"}
	}
	userID, err := uuid.Parse(raw.UserID)
	if err != nil || userID == uuid.Nil {
		return command{}, &domain.ValidationError{Detail: "user_id must be a UUID"}
	}
	driverID, err := uuid.Parse(raw.DriverID)
	if err != nil || driverID == uuid.Nil {
		return command{}, &domain.ValidationError{Detail: "driver_id must be a UUID"}
	}
	if raw.StartPoint == nil || raw.EndPoint == nil {
		return command{}, &domain.ValidationError{Detail: "start_point and end_point are required"}
	}
	if raw.Price == nil {
		return command{}, &domain.ValidationError{Detail: "price is required"}
	}
	if _, err := time.Parse(time.RFC3339Nano, raw.IssuedAt); err != nil {
		return command{}, &domain.ValidationError{Detail: "issued_at must be RFC3339"}
	}
	in := model.CreateTrip{
		UserID:   userID,
		DriverID: driverID,
		StartLat: raw.StartPoint.Latitude,
		StartLon: raw.StartPoint.Longitude,
		EndLat:   raw.EndPoint.Latitude,
		EndLon:   raw.EndPoint.Longitude,
		Price:    *raw.Price,
	}
	if err := domain.ValidateCreate(in.UserID, in.DriverID, in.StartLat, in.StartLon, in.EndLat, in.EndLon, in.Price); err != nil {
		return command{}, err
	}
	return command{CommandID: commandID, Create: in}, nil
}

type rawCommand struct {
	CommandID  string    `json:"command_id"`
	UserID     string    `json:"user_id"`
	DriverID   string    `json:"driver_id"`
	StartPoint *rawPoint `json:"start_point"`
	EndPoint   *rawPoint `json:"end_point"`
	Price      *int64    `json:"price"`
	IssuedAt   string    `json:"issued_at"`
}

type rawPoint struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}
