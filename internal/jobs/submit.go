package jobs

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/Amir-Hossein-shamsi/JobRelay/internal/reports"
)

const (
	KindSales  = "sales_report"
	KindOrders = "orders_report"

	StatusQueued    = "queued"
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusRetryWait = "retry_wait"
)

type Request struct {
	Kind  string `json:"kind"`
	Start string `json:"start"`
	End   string `json:"end"`
}

func NormalizeRequest(kind, start, end string) (Request, error) {
	req := Request{
		Kind:  strings.TrimSpace(kind),
		Start: strings.TrimSpace(start),
		End:   strings.TrimSpace(end),
	}
	if req.Kind != KindSales && req.Kind != KindOrders {
		return Request{}, fmt.Errorf("unsupported report kind")
	}
	if _, _, err := reports.ParseJalaliRange(req.Start, req.End); err != nil {
		return Request{}, err
	}
	return req, nil
}

func HashRequest(req Request) string {
	sum := sha256.Sum256([]byte(req.Kind + "\n" + req.Start + "\n" + req.End))
	return hex.EncodeToString(sum[:])
}
