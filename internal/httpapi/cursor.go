package httpapi

import (
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/Amir-Hossein-shamsi/JobRelay/internal/postgres"
	"github.com/google/uuid"
)

func encodeJobCursor(createdAt time.Time, id uuid.UUID) string {
	raw := createdAt.UTC().Format(time.RFC3339Nano) + "|" + id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeJobCursor(value string) (*postgres.JobCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return nil, fmt.Errorf("invalid cursor")
	}
	created, idText, ok := strings.Cut(string(raw), "|")
	if !ok {
		return nil, fmt.Errorf("invalid cursor")
	}
	createdAt, err := time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return nil, fmt.Errorf("invalid cursor")
	}
	id, err := uuid.Parse(idText)
	if err != nil {
		return nil, fmt.Errorf("invalid cursor")
	}
	return &postgres.JobCursor{CreatedAt: createdAt, ID: id}, nil
}
