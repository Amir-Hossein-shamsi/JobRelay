package ingest

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

var identRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

var requiredTargets = []string{"id", "status", "ordered_at", "total_amount"}

var allowedStatus = map[string]struct{}{
	"paid":      {},
	"pending":   {},
	"cancelled": {},
}

type Defaults struct {
	Currency string `yaml:"currency"`
}

type Mapping struct {
	StoreID   string            `yaml:"store_id"`
	Defaults  Defaults          `yaml:"defaults"`
	Columns   map[string]string `yaml:"columns"`
	StatusMap map[string]string `yaml:"status_map"`
}

type Order struct {
	ID          string
	StoreID     string
	Status      string
	OrderedAt   time.Time
	PaidAt      *time.Time
	TotalAmount int64
	Currency    string
}

func LoadMapping(path string) (Mapping, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Mapping{}, err
	}
	var m Mapping
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return Mapping{}, err
	}
	if err := m.Validate(); err != nil {
		return Mapping{}, err
	}
	return m, nil
}

func (m Mapping) Validate() error {
	if strings.TrimSpace(m.StoreID) == "" && strings.TrimSpace(m.Columns["store_id"]) == "" {
		return fmt.Errorf("store_id is required in the mapping file or columns")
	}
	if strings.TrimSpace(m.Defaults.Currency) == "" && strings.TrimSpace(m.Columns["currency"]) == "" {
		return fmt.Errorf("currency is required in defaults or columns")
	}
	for _, target := range requiredTargets {
		src := strings.TrimSpace(m.Columns[target])
		if src == "" {
			return fmt.Errorf("columns.%s is required", target)
		}
		if !ValidIdentifier(src) {
			return fmt.Errorf("invalid source column %q", src)
		}
	}
	for target, src := range m.Columns {
		if strings.TrimSpace(src) == "" {
			return fmt.Errorf("columns.%s is empty", target)
		}
		if !ValidIdentifier(src) {
			return fmt.Errorf("invalid source column %q", src)
		}
	}
	return nil
}

func ValidIdentifier(name string) bool {
	return identRE.MatchString(name)
}

func TransformRow(m Mapping, src map[string]string) (Order, error) {
	get := func(target string) string {
		col := m.Columns[target]
		if col == "" {
			return ""
		}
		return strings.TrimSpace(src[col])
	}

	id := get("id")
	if id == "" {
		return Order{}, fmt.Errorf("id is empty")
	}

	storeID := get("store_id")
	if storeID == "" {
		storeID = strings.TrimSpace(m.StoreID)
	}
	if storeID == "" {
		return Order{}, fmt.Errorf("store_id is empty")
	}

	statusRaw := get("status")
	status := statusRaw
	if mapped, ok := m.StatusMap[statusRaw]; ok {
		status = mapped
	}
	if _, ok := allowedStatus[status]; !ok {
		return Order{}, fmt.Errorf("unknown status %q", statusRaw)
	}

	orderedAt, err := parseTime(get("ordered_at"))
	if err != nil {
		return Order{}, fmt.Errorf("ordered_at: %w", err)
	}

	var paidAt *time.Time
	if paidRaw := get("paid_at"); paidRaw != "" {
		t, err := parseTime(paidRaw)
		if err != nil {
			return Order{}, fmt.Errorf("paid_at: %w", err)
		}
		paidAt = &t
	}

	amount, err := strconv.ParseInt(get("total_amount"), 10, 64)
	if err != nil {
		return Order{}, fmt.Errorf("total_amount: %w", err)
	}

	currency := get("currency")
	if currency == "" {
		currency = strings.TrimSpace(m.Defaults.Currency)
	}
	if currency == "" {
		return Order{}, fmt.Errorf("currency is empty")
	}

	return Order{
		ID:          id,
		StoreID:     storeID,
		Status:      status,
		OrderedAt:   orderedAt,
		PaidAt:      paidAt,
		TotalAmount: amount,
		Currency:    currency,
	}, nil
}

func parseTime(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, fmt.Errorf("empty timestamp")
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999 -0700 MST",
		"2006-01-02 15:04:05 -0700 MST",
		"2006-01-02 15:04:05",
		"2006-01-02",
	} {
		if t, err := time.Parse(layout, value); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid timestamp %q", value)
}
