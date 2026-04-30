package task

import (
	"context"
	"time"

	taskdomain "example.com/taskservice/internal/domain/task"
)

type Repository interface {
	Create(ctx context.Context, task *taskdomain.Task) (*taskdomain.Task, error)
	CreateIfNotExists(ctx context.Context, task *taskdomain.Task) (*taskdomain.Task, bool, error)
	CreateRecurrenceRule(ctx context.Context, rule *taskdomain.RecurrenceRule) (*taskdomain.RecurrenceRule, error)
	UpdateRecurrenceRule(ctx context.Context, rule *taskdomain.RecurrenceRule) (*taskdomain.RecurrenceRule, error)
	ListDueRecurrenceRules(ctx context.Context, dueAtOrBefore time.Time, limit int) ([]taskdomain.RecurrenceRule, error)
	UpdateRecurrenceRuleNextRun(ctx context.Context, ruleID int64, nextRunDate *time.Time, active bool, updatedAt time.Time) error
	DeleteRecurrenceTasksAfterDate(ctx context.Context, recurrenceID int64, date time.Time) error
	DeleteSeries(ctx context.Context, recurrenceID int64) error
	GetByID(ctx context.Context, id int64) (*taskdomain.Task, error)
	Update(ctx context.Context, task *taskdomain.Task) (*taskdomain.Task, error)
	Delete(ctx context.Context, id int64) error
	List(ctx context.Context) ([]taskdomain.Task, error)
}

type Usecase interface {
	Create(ctx context.Context, input CreateInput) (*taskdomain.Task, error)
	GetByID(ctx context.Context, id int64) (*taskdomain.Task, error)
	Update(ctx context.Context, id int64, input UpdateInput) (*taskdomain.Task, error)
	Delete(ctx context.Context, id int64) error
	DeleteSeries(ctx context.Context, id int64) error
	PauseSeries(ctx context.Context, id int64) error
	ResumeSeries(ctx context.Context, id int64) error
	List(ctx context.Context) ([]taskdomain.Task, error)
}

type RecurrenceGenerator interface {
	GenerateRecurringTasks(ctx context.Context) error
}

type RecurrenceGeneratorWithStats interface {
	GenerateRecurringTasksWithStats(ctx context.Context) (GenerationStats, error)
}

type GenerationStats struct {
	ProcessedSeries int
}

type CreateInput struct {
	Title       string
	Description string
	Status      taskdomain.Status
	Recurrence  *RecurrenceInput
}

type UpdateInput struct {
	Title       string
	Description string
	Status      taskdomain.Status
	Recurrence  *RecurrenceInput
}

type RecurrenceInput struct {
	Type          taskdomain.RecurrenceType
	EveryNDays    int
	DayOfMonth    int
	MonthParity   taskdomain.MonthParity
	SpecificDates []time.Time
	Timezone      string
	StartDate     *time.Time
}
