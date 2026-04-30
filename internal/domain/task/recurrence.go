package task

import "time"

type RecurrenceType string

const (
	RecurrenceTypeDaily      RecurrenceType = "daily"
	RecurrenceTypeMonthlyDay RecurrenceType = "monthly_day"
	RecurrenceTypeDates      RecurrenceType = "specific_dates"
	RecurrenceTypeParity     RecurrenceType = "month_parity"
)

type MonthParity string

const (
	MonthParityEven MonthParity = "even"
	MonthParityOdd  MonthParity = "odd"
)

type Recurrence struct {
	Type          RecurrenceType `json:"type"`
	EveryNDays    int            `json:"every_n_days,omitempty"`
	DayOfMonth    int            `json:"day_of_month,omitempty"`
	MonthParity   MonthParity    `json:"month_parity,omitempty"`
	SpecificDates []time.Time    `json:"specific_dates,omitempty"`
	Timezone      string         `json:"timezone"`
	StartDate     time.Time      `json:"start_date"`
}

type RecurrenceRule struct {
	ID          int64
	Title       string
	Description string
	Status      Status
	Schedule    Recurrence
	NextRunDate *time.Time
	Active      bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (r RecurrenceType) Valid() bool {
	switch r {
	case RecurrenceTypeDaily, RecurrenceTypeMonthlyDay, RecurrenceTypeDates, RecurrenceTypeParity:
		return true
	default:
		return false
	}
}

func (p MonthParity) Valid() bool {
	switch p {
	case MonthParityEven, MonthParityOdd:
		return true
	default:
		return false
	}
}
