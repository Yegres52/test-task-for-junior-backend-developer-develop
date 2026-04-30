package handlers

import (
	"time"

	taskdomain "example.com/taskservice/internal/domain/task"
)

const dateLayout = "2006-01-02"

type recurrenceMutationDTO struct {
	Type          taskdomain.RecurrenceType `json:"type"`
	EveryNDays    *int                      `json:"every_n_days,omitempty"`
	DayOfMonth    *int                      `json:"day_of_month,omitempty"`
	MonthParity   taskdomain.MonthParity    `json:"month_parity,omitempty"`
	SpecificDates []string                  `json:"specific_dates,omitempty"`
	Timezone      *string                   `json:"timezone,omitempty"`
	StartDate     *string                   `json:"start_date,omitempty"`
}

type taskMutationDTO struct {
	Title       string                 `json:"title"`
	Description string                 `json:"description"`
	Status      taskdomain.Status      `json:"status"`
	Recurrence  *recurrenceMutationDTO `json:"recurrence,omitempty"`
}

type recurrenceDTO struct {
	Type          taskdomain.RecurrenceType `json:"type"`
	EveryNDays    int                       `json:"every_n_days,omitempty"`
	DayOfMonth    int                       `json:"day_of_month,omitempty"`
	MonthParity   taskdomain.MonthParity    `json:"month_parity,omitempty"`
	SpecificDates []string                  `json:"specific_dates,omitempty"`
	Timezone      string                    `json:"timezone"`
	StartDate     string                    `json:"start_date"`
}

type taskDTO struct {
	ID          int64             `json:"id"`
	Title       string            `json:"title"`
	Description string            `json:"description"`
	Status      taskdomain.Status `json:"status"`
	DueDate     *string           `json:"due_date,omitempty"`
	Recurrence  *recurrenceDTO    `json:"recurrence,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
}

func newTaskDTO(task *taskdomain.Task) taskDTO {
	response := taskDTO{
		ID:          task.ID,
		Title:       task.Title,
		Description: task.Description,
		Status:      task.Status,
		DueDate:     formatDatePtr(task.DueDate),
		CreatedAt:   task.CreatedAt,
		UpdatedAt:   task.UpdatedAt,
	}

	if task.Recurrence != nil {
		timezone := task.Recurrence.Timezone
		if timezone == "" {
			timezone = "UTC"
		}
		response.Recurrence = &recurrenceDTO{
			Type:          task.Recurrence.Type,
			EveryNDays:    task.Recurrence.EveryNDays,
			DayOfMonth:    task.Recurrence.DayOfMonth,
			MonthParity:   task.Recurrence.MonthParity,
			SpecificDates: formatDates(task.Recurrence.SpecificDates),
			Timezone:      timezone,
			StartDate:     task.Recurrence.StartDate.UTC().Format(dateLayout),
		}
	}

	return response
}

func formatDatePtr(value *time.Time) *string {
	if value == nil {
		return nil
	}
	formatted := value.UTC().Format(dateLayout)
	return &formatted
}

func formatDates(values []time.Time) []string {
	if len(values) == 0 {
		return nil
	}

	result := make([]string, 0, len(values))
	for i := range values {
		result = append(result, values[i].UTC().Format(dateLayout))
	}

	return result
}
