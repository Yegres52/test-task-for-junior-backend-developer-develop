package task

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"testing"
	"time"

	taskdomain "example.com/taskservice/internal/domain/task"
)

func TestServiceCreateRecurringDailyGeneratesWindow(t *testing.T) {
	repo := newMemoryRepository()
	now := mustDate(t, "2026-04-23")

	svc := NewService(repo)
	svc.now = func() time.Time { return now }

	created, err := svc.Create(context.Background(), CreateInput{
		Title:       "Daily call",
		Description: "Patients",
		Status:      taskdomain.StatusNew,
		Recurrence: &RecurrenceInput{
			Type:       taskdomain.RecurrenceTypeDaily,
			EveryNDays: 2,
		},
	})
	if err != nil {
		t.Fatalf("create recurring task: %v", err)
	}

	if created.DueDate == nil || !sameDate(*created.DueDate, now) {
		t.Fatalf("unexpected first due date: %#v", created.DueDate)
	}

	tasks, err := svc.List(context.Background())
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if len(tasks) != 16 {
		t.Fatalf("expected 16 generated tasks, got %d", len(tasks))
	}

	rules := repo.rules()
	if len(rules) != 1 {
		t.Fatalf("expected 1 recurrence rule, got %d", len(rules))
	}

	nextExpected := mustDate(t, "2026-05-25")
	if rules[0].NextRunDate == nil || !sameDate(*rules[0].NextRunDate, nextExpected) {
		t.Fatalf("unexpected next run date: %#v", rules[0].NextRunDate)
	}
}

func TestServiceUpdateRecurringRuleRegeneratesFutureTasks(t *testing.T) {
	repo := newMemoryRepository()
	now := mustDate(t, "2026-04-23")

	svc := NewService(repo)
	svc.now = func() time.Time { return now }

	_, err := svc.Create(context.Background(), CreateInput{
		Title:       "Daily call",
		Description: "Patients",
		Status:      taskdomain.StatusNew,
		Recurrence: &RecurrenceInput{
			Type:       taskdomain.RecurrenceTypeDaily,
			EveryNDays: 2,
		},
	})
	if err != nil {
		t.Fatalf("create recurring task: %v", err)
	}

	taskToUpdate := repo.taskByDueDate(mustDate(t, "2026-04-25"))
	if taskToUpdate == nil {
		t.Fatal("task for update not found")
	}

	updated, err := svc.Update(context.Background(), taskToUpdate.ID, UpdateInput{
		Title:       "Inventory",
		Description: "Warehouse",
		Status:      taskdomain.StatusInProgress,
		Recurrence: &RecurrenceInput{
			Type:       taskdomain.RecurrenceTypeMonthlyDay,
			DayOfMonth: 26,
		},
	})
	if err != nil {
		t.Fatalf("update recurring task: %v", err)
	}

	if updated.Title != "Inventory" || updated.Status != taskdomain.StatusInProgress {
		t.Fatalf("task not updated, got %#v", updated)
	}

	all := repo.tasks()
	dates := collectDueDates(all)

	if containsDate(dates, mustDate(t, "2026-04-27")) {
		t.Fatalf("old future recurrence date still exists, dates=%v", dates)
	}
	if !containsDate(dates, mustDate(t, "2026-04-26")) {
		t.Fatalf("new recurrence date was not generated, dates=%v", dates)
	}
	if !containsDate(dates, mustDate(t, "2026-04-25")) {
		t.Fatalf("current instance should stay, dates=%v", dates)
	}
}

func TestServiceUpdateRejectsRecurrenceForOneTimeTask(t *testing.T) {
	repo := newMemoryRepository()
	now := mustDate(t, "2026-04-23")

	svc := NewService(repo)
	svc.now = func() time.Time { return now }

	created, err := svc.Create(context.Background(), CreateInput{
		Title:       "One time",
		Description: "Task",
		Status:      taskdomain.StatusNew,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	_, err = svc.Update(context.Background(), created.ID, UpdateInput{
		Title:       "Changed",
		Description: "Changed",
		Status:      taskdomain.StatusDone,
		Recurrence: &RecurrenceInput{
			Type:       taskdomain.RecurrenceTypeDaily,
			EveryNDays: 1,
		},
	})
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}

	found, err := svc.GetByID(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("get by id: %v", err)
	}

	if found.Title != "One time" {
		t.Fatalf("task should remain unchanged, got title %q", found.Title)
	}
}

func TestServiceCreateRejectsPastSpecificDates(t *testing.T) {
	repo := newMemoryRepository()
	now := mustDate(t, "2026-04-23")

	svc := NewService(repo)
	svc.now = func() time.Time { return now }

	_, err := svc.Create(context.Background(), CreateInput{
		Title:       "Specific",
		Description: "Dates",
		Status:      taskdomain.StatusNew,
		Recurrence: &RecurrenceInput{
			Type: taskdomain.RecurrenceTypeDates,
			SpecificDates: []time.Time{
				mustDate(t, "2026-04-20"),
				mustDate(t, "2026-04-22"),
			},
		},
	})
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
}

func TestServiceCreateRejectsInvalidTimezone(t *testing.T) {
	repo := newMemoryRepository()
	now := mustDate(t, "2026-04-23")

	svc := NewService(repo)
	svc.now = func() time.Time { return now }

	_, err := svc.Create(context.Background(), CreateInput{
		Title:       "Daily call",
		Description: "Patients",
		Status:      taskdomain.StatusNew,
		Recurrence: &RecurrenceInput{
			Type:       taskdomain.RecurrenceTypeDaily,
			EveryNDays: 1,
			Timezone:   "Mars/Phobos",
		},
	})
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
}

func TestServiceCreateUsesTimezoneLocalTodayAsDefaultStartDate(t *testing.T) {
	repo := newMemoryRepository()
	now := time.Date(2026, 4, 23, 23, 30, 0, 0, time.UTC)

	svc := NewService(repo)
	svc.now = func() time.Time { return now }

	created, err := svc.Create(context.Background(), CreateInput{
		Title:       "Tokyo daily",
		Description: "Patients",
		Status:      taskdomain.StatusNew,
		Recurrence: &RecurrenceInput{
			Type:       taskdomain.RecurrenceTypeDaily,
			EveryNDays: 1,
			Timezone:   "Asia/Tokyo",
		},
	})
	if err != nil {
		t.Fatalf("create recurring task: %v", err)
	}

	expected := mustDate(t, "2026-04-24")
	if created.DueDate == nil || !sameDate(*created.DueDate, expected) {
		t.Fatalf("expected first due date %s, got %#v", expected.Format("2006-01-02"), created.DueDate)
	}

	rules := repo.rules()
	if len(rules) != 1 {
		t.Fatalf("expected 1 recurrence rule, got %d", len(rules))
	}
	if rules[0].Schedule.Timezone != "Asia/Tokyo" {
		t.Fatalf("expected timezone Asia/Tokyo, got %q", rules[0].Schedule.Timezone)
	}
	if !sameDate(rules[0].Schedule.StartDate, expected) {
		t.Fatalf("expected start date %s, got %s", expected.Format("2006-01-02"), rules[0].Schedule.StartDate.Format("2006-01-02"))
	}
}

func TestCurrentDateInTimezoneAroundDSTStart(t *testing.T) {
	beforeJumpUTC := time.Date(2026, 3, 8, 4, 30, 0, 0, time.UTC)
	afterJumpUTC := time.Date(2026, 3, 8, 7, 30, 0, 0, time.UTC)

	before := currentDateInTimezone(beforeJumpUTC, "America/New_York")
	after := currentDateInTimezone(afterJumpUTC, "America/New_York")

	if !sameDate(before, mustDate(t, "2026-03-07")) {
		t.Fatalf("unexpected date before DST jump: %s", before.Format("2006-01-02"))
	}
	if !sameDate(after, mustDate(t, "2026-03-08")) {
		t.Fatalf("unexpected date after DST jump: %s", after.Format("2006-01-02"))
	}
}

func TestServiceCreateUsesTimezoneLocalDateAroundDSTStart(t *testing.T) {
	repo := newMemoryRepository()
	now := time.Date(2026, 3, 8, 4, 30, 0, 0, time.UTC)

	svc := NewService(repo)
	svc.now = func() time.Time { return now }

	created, err := svc.Create(context.Background(), CreateInput{
		Title:       "NY daily",
		Description: "Patients",
		Status:      taskdomain.StatusNew,
		Recurrence: &RecurrenceInput{
			Type:       taskdomain.RecurrenceTypeDaily,
			EveryNDays: 1,
			Timezone:   "America/New_York",
		},
	})
	if err != nil {
		t.Fatalf("create recurring task: %v", err)
	}

	expected := mustDate(t, "2026-03-07")
	if created.DueDate == nil || !sameDate(*created.DueDate, expected) {
		t.Fatalf("expected first due date %s, got %#v", expected.Format("2006-01-02"), created.DueDate)
	}
}

func TestServiceGenerateRecurringTasksWithStats(t *testing.T) {
	repo := newMemoryRepository()
	current := mustDate(t, "2026-04-23")

	svc := NewService(repo)
	svc.now = func() time.Time { return current }

	created, err := svc.Create(context.Background(), CreateInput{
		Title:       "Daily call",
		Description: "Patients",
		Status:      taskdomain.StatusNew,
		Recurrence: &RecurrenceInput{
			Type:       taskdomain.RecurrenceTypeDaily,
			EveryNDays: 1,
		},
	})
	if err != nil {
		t.Fatalf("create recurring task: %v", err)
	}
	if created.RecurrenceID == nil {
		t.Fatal("expected recurrence id on created task")
	}

	current = mustDate(t, "2026-05-30")
	stats, err := svc.GenerateRecurringTasksWithStats(context.Background())
	if err != nil {
		t.Fatalf("generate recurring tasks with stats: %v", err)
	}
	if stats.ProcessedSeries < 1 {
		t.Fatalf("expected processed series > 0, got %d", stats.ProcessedSeries)
	}
}

func TestServiceGenerateRecurringTasksLargeVolumeBatching(t *testing.T) {
	repo := newMemoryRepository()
	now := mustDate(t, "2026-04-23")

	svc := NewService(repo)
	svc.now = func() time.Time { return now }

	totalRules := recurrenceBatchLimit + 25
	for i := 0; i < totalRules; i++ {
		nextRun := now
		_, err := repo.CreateRecurrenceRule(context.Background(), &taskdomain.RecurrenceRule{
			Title:       fmt.Sprintf("Rule %d", i),
			Description: "Load test",
			Status:      taskdomain.StatusNew,
			Schedule: taskdomain.Recurrence{
				Type:       taskdomain.RecurrenceTypeDaily,
				EveryNDays: 1,
				Timezone:   "UTC",
				StartDate:  now,
			},
			NextRunDate: &nextRun,
			Active:      true,
			CreatedAt:   now,
			UpdatedAt:   now,
		})
		if err != nil {
			t.Fatalf("create recurrence rule %d: %v", i, err)
		}
	}

	first, err := svc.GenerateRecurringTasksWithStats(context.Background())
	if err != nil {
		t.Fatalf("first high-volume generation: %v", err)
	}
	if first.ProcessedSeries != recurrenceBatchLimit {
		t.Fatalf("unexpected first batch size: got %d, want %d", first.ProcessedSeries, recurrenceBatchLimit)
	}

	second, err := svc.GenerateRecurringTasksWithStats(context.Background())
	if err != nil {
		t.Fatalf("second high-volume generation: %v", err)
	}
	if second.ProcessedSeries != totalRules-recurrenceBatchLimit {
		t.Fatalf("unexpected second batch size: got %d, want %d", second.ProcessedSeries, totalRules-recurrenceBatchLimit)
	}
}

func BenchmarkServiceGenerateRecurringTasksLargeVolume(b *testing.B) {
	now := time.Date(2026, 4, 23, 0, 0, 0, 0, time.UTC)
	ctx := context.Background()

	for i := 0; i < b.N; i++ {
		b.StopTimer()

		repo := newMemoryRepository()
		svc := NewService(repo)
		svc.now = func() time.Time { return now }

		for j := 0; j < recurrenceBatchLimit; j++ {
			nextRun := now
			_, err := repo.CreateRecurrenceRule(ctx, &taskdomain.RecurrenceRule{
				Title:       fmt.Sprintf("Rule %d", j),
				Description: "Benchmark",
				Status:      taskdomain.StatusNew,
				Schedule: taskdomain.Recurrence{
					Type:       taskdomain.RecurrenceTypeDaily,
					EveryNDays: 1,
					Timezone:   "UTC",
					StartDate:  now,
				},
				NextRunDate: &nextRun,
				Active:      true,
				CreatedAt:   now,
				UpdatedAt:   now,
			})
			if err != nil {
				b.Fatalf("create recurrence rule %d: %v", j, err)
			}
		}

		b.StartTimer()
		if _, err := svc.GenerateRecurringTasksWithStats(ctx); err != nil {
			b.Fatalf("generate recurring tasks: %v", err)
		}
	}
}

func TestServiceDeleteSeriesDeletesAllRecurringInstances(t *testing.T) {
	repo := newMemoryRepository()
	now := mustDate(t, "2026-04-23")

	svc := NewService(repo)
	svc.now = func() time.Time { return now }

	created, err := svc.Create(context.Background(), CreateInput{
		Title:       "Daily call",
		Description: "Patients",
		Status:      taskdomain.StatusNew,
		Recurrence: &RecurrenceInput{
			Type:       taskdomain.RecurrenceTypeDaily,
			EveryNDays: 2,
		},
	})
	if err != nil {
		t.Fatalf("create recurring task: %v", err)
	}

	if err := svc.DeleteSeries(context.Background(), created.ID); err != nil {
		t.Fatalf("delete series: %v", err)
	}

	tasks, err := svc.List(context.Background())
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if len(tasks) != 0 {
		t.Fatalf("expected no tasks after series deletion, got %d", len(tasks))
	}

	if len(repo.rules()) != 0 {
		t.Fatalf("expected no recurrence rules after series deletion")
	}
}

func TestServicePauseAndResumeSeries(t *testing.T) {
	repo := newMemoryRepository()
	current := mustDate(t, "2026-04-23")

	svc := NewService(repo)
	svc.now = func() time.Time { return current }

	created, err := svc.Create(context.Background(), CreateInput{
		Title:       "Daily call",
		Description: "Patients",
		Status:      taskdomain.StatusNew,
		Recurrence: &RecurrenceInput{
			Type:       taskdomain.RecurrenceTypeDaily,
			EveryNDays: 2,
		},
	})
	if err != nil {
		t.Fatalf("create recurring task: %v", err)
	}

	tasksBeforePause, err := svc.List(context.Background())
	if err != nil {
		t.Fatalf("list tasks before pause: %v", err)
	}

	if err := svc.PauseSeries(context.Background(), created.ID); err != nil {
		t.Fatalf("pause series: %v", err)
	}

	rules := repo.rules()
	if len(rules) != 1 || rules[0].Active {
		t.Fatalf("series should be paused, rules=%#v", rules)
	}
	if rules[0].NextRunDate != nil {
		t.Fatalf("paused series must not have next run date, got %#v", rules[0].NextRunDate)
	}

	current = mustDate(t, "2026-05-30")
	if err := svc.GenerateRecurringTasks(context.Background()); err != nil {
		t.Fatalf("generate recurring while paused: %v", err)
	}
	tasksWhilePaused, err := svc.List(context.Background())
	if err != nil {
		t.Fatalf("list tasks while paused: %v", err)
	}
	if len(tasksWhilePaused) != len(tasksBeforePause) {
		t.Fatalf("tasks changed while paused, before=%d after=%d", len(tasksBeforePause), len(tasksWhilePaused))
	}

	if err := svc.ResumeSeries(context.Background(), created.ID); err != nil {
		t.Fatalf("resume series: %v", err)
	}

	afterResumeRules := repo.rules()
	if len(afterResumeRules) != 1 || !afterResumeRules[0].Active || afterResumeRules[0].NextRunDate == nil {
		t.Fatalf("series should be resumed, rules=%#v", afterResumeRules)
	}

	tasksAfterResume, err := svc.List(context.Background())
	if err != nil {
		t.Fatalf("list tasks after resume: %v", err)
	}
	if len(tasksAfterResume) <= len(tasksBeforePause) {
		t.Fatalf("resume should generate future tasks, before=%d after=%d", len(tasksBeforePause), len(tasksAfterResume))
	}
	if !containsDate(collectDueDates(tasksAfterResume), mustDate(t, "2026-05-31")) {
		t.Fatalf("expected resumed schedule to include 2026-05-31")
	}
}

func TestServicePauseSeriesRejectsOneTimeTask(t *testing.T) {
	repo := newMemoryRepository()
	now := mustDate(t, "2026-04-23")

	svc := NewService(repo)
	svc.now = func() time.Time { return now }

	created, err := svc.Create(context.Background(), CreateInput{
		Title:       "One time",
		Description: "Task",
		Status:      taskdomain.StatusNew,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	if err := svc.PauseSeries(context.Background(), created.ID); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
}

func TestServiceCreateSpecificDatesGeneratesOnlyConfiguredDates(t *testing.T) {
	repo := newMemoryRepository()
	now := mustDate(t, "2026-04-23")

	svc := NewService(repo)
	svc.now = func() time.Time { return now }

	created, err := svc.Create(context.Background(), CreateInput{
		Title:       "Specific dates",
		Description: "Follow-up",
		Status:      taskdomain.StatusNew,
		Recurrence: &RecurrenceInput{
			Type: taskdomain.RecurrenceTypeDates,
			SpecificDates: []time.Time{
				mustDate(t, "2026-04-28"),
				mustDate(t, "2026-04-24"),
				mustDate(t, "2026-04-24"),
				mustDate(t, "2026-05-10"),
			},
		},
	})
	if err != nil {
		t.Fatalf("create specific dates recurrence: %v", err)
	}

	if created.DueDate == nil || !sameDate(*created.DueDate, mustDate(t, "2026-04-24")) {
		t.Fatalf("unexpected created due date: %#v", created.DueDate)
	}

	tasks, err := svc.List(context.Background())
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}

	dates := collectDueDates(tasks)
	if len(dates) != 3 {
		t.Fatalf("expected 3 unique dates, got %d (%v)", len(dates), dates)
	}
	if !containsDate(dates, mustDate(t, "2026-04-24")) ||
		!containsDate(dates, mustDate(t, "2026-04-28")) ||
		!containsDate(dates, mustDate(t, "2026-05-10")) {
		t.Fatalf("unexpected generated dates: %v", dates)
	}

	rules := repo.rules()
	if len(rules) != 1 {
		t.Fatalf("expected 1 rule, got %d", len(rules))
	}
	if rules[0].Active {
		t.Fatalf("expected rule to become inactive after exhausting specific dates")
	}
	if rules[0].NextRunDate != nil {
		t.Fatalf("expected next run to be nil, got %#v", rules[0].NextRunDate)
	}
}

type memoryRepository struct {
	nextTaskID int64
	nextRuleID int64
	tasksMap   map[int64]*taskdomain.Task
	rulesMap   map[int64]*taskdomain.RecurrenceRule
}

func newMemoryRepository() *memoryRepository {
	return &memoryRepository{
		nextTaskID: 1,
		nextRuleID: 1,
		tasksMap:   make(map[int64]*taskdomain.Task),
		rulesMap:   make(map[int64]*taskdomain.RecurrenceRule),
	}
}

func (m *memoryRepository) Create(_ context.Context, task *taskdomain.Task) (*taskdomain.Task, error) {
	copyTask := cloneTask(task)
	copyTask.ID = m.nextTaskID
	m.nextTaskID++
	m.withRecurrence(copyTask)
	m.tasksMap[copyTask.ID] = copyTask
	return cloneTask(copyTask), nil
}

func (m *memoryRepository) CreateIfNotExists(_ context.Context, task *taskdomain.Task) (*taskdomain.Task, bool, error) {
	if task.RecurrenceID != nil && task.DueDate != nil {
		for _, existing := range m.tasksMap {
			if existing.RecurrenceID == nil || existing.DueDate == nil {
				continue
			}
			if *existing.RecurrenceID == *task.RecurrenceID && sameDate(*existing.DueDate, *task.DueDate) {
				return nil, false, nil
			}
		}
	}

	created, err := m.Create(context.Background(), task)
	return created, true, err
}

func (m *memoryRepository) CreateRecurrenceRule(_ context.Context, rule *taskdomain.RecurrenceRule) (*taskdomain.RecurrenceRule, error) {
	copyRule := cloneRule(rule)
	copyRule.ID = m.nextRuleID
	m.nextRuleID++
	m.rulesMap[copyRule.ID] = copyRule
	return cloneRule(copyRule), nil
}

func (m *memoryRepository) UpdateRecurrenceRule(_ context.Context, rule *taskdomain.RecurrenceRule) (*taskdomain.RecurrenceRule, error) {
	existing, ok := m.rulesMap[rule.ID]
	if !ok {
		return nil, taskdomain.ErrNotFound
	}

	existing.Title = rule.Title
	existing.Description = rule.Description
	existing.Status = rule.Status
	existing.Schedule = cloneRule(rule).Schedule
	existing.NextRunDate = cloneTimePtr(rule.NextRunDate)
	existing.Active = rule.Active
	existing.UpdatedAt = rule.UpdatedAt

	return cloneRule(existing), nil
}

func (m *memoryRepository) ListDueRecurrenceRules(_ context.Context, dueAtOrBefore time.Time, limit int) ([]taskdomain.RecurrenceRule, error) {
	rules := make([]taskdomain.RecurrenceRule, 0)
	for _, rule := range m.rulesMap {
		if !rule.Active || rule.NextRunDate == nil {
			continue
		}
		if rule.NextRunDate.After(dueAtOrBefore) {
			continue
		}
		rules = append(rules, *cloneRule(rule))
	}

	sort.Slice(rules, func(i, j int) bool {
		if rules[i].NextRunDate.Equal(*rules[j].NextRunDate) {
			return rules[i].ID < rules[j].ID
		}
		return rules[i].NextRunDate.Before(*rules[j].NextRunDate)
	})

	if len(rules) > limit {
		rules = rules[:limit]
	}

	return rules, nil
}

func (m *memoryRepository) UpdateRecurrenceRuleNextRun(_ context.Context, ruleID int64, nextRunDate *time.Time, active bool, updatedAt time.Time) error {
	rule, ok := m.rulesMap[ruleID]
	if !ok {
		return taskdomain.ErrNotFound
	}

	rule.NextRunDate = cloneTimePtr(nextRunDate)
	rule.Active = active
	rule.UpdatedAt = updatedAt
	return nil
}

func (m *memoryRepository) DeleteRecurrenceTasksAfterDate(_ context.Context, recurrenceID int64, date time.Time) error {
	for id, task := range m.tasksMap {
		if task.RecurrenceID == nil || task.DueDate == nil {
			continue
		}
		if *task.RecurrenceID == recurrenceID && task.DueDate.After(date) {
			delete(m.tasksMap, id)
		}
	}
	return nil
}

func (m *memoryRepository) DeleteSeries(_ context.Context, recurrenceID int64) error {
	if _, ok := m.rulesMap[recurrenceID]; !ok {
		return taskdomain.ErrNotFound
	}

	delete(m.rulesMap, recurrenceID)
	for id, task := range m.tasksMap {
		if task.RecurrenceID == nil {
			continue
		}
		if *task.RecurrenceID == recurrenceID {
			delete(m.tasksMap, id)
		}
	}

	return nil
}

func (m *memoryRepository) GetByID(_ context.Context, id int64) (*taskdomain.Task, error) {
	task, ok := m.tasksMap[id]
	if !ok {
		return nil, taskdomain.ErrNotFound
	}
	return cloneTask(task), nil
}

func (m *memoryRepository) Update(_ context.Context, task *taskdomain.Task) (*taskdomain.Task, error) {
	existing, ok := m.tasksMap[task.ID]
	if !ok {
		return nil, taskdomain.ErrNotFound
	}

	existing.Title = task.Title
	existing.Description = task.Description
	existing.Status = task.Status
	existing.UpdatedAt = task.UpdatedAt

	m.withRecurrence(existing)
	return cloneTask(existing), nil
}

func (m *memoryRepository) Delete(_ context.Context, id int64) error {
	if _, ok := m.tasksMap[id]; !ok {
		return taskdomain.ErrNotFound
	}
	delete(m.tasksMap, id)
	return nil
}

func (m *memoryRepository) List(_ context.Context) ([]taskdomain.Task, error) {
	result := make([]taskdomain.Task, 0, len(m.tasksMap))
	for _, task := range m.tasksMap {
		result = append(result, *cloneTask(task))
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID > result[j].ID })
	return result, nil
}

func (m *memoryRepository) withRecurrence(task *taskdomain.Task) {
	if task.RecurrenceID == nil {
		task.Recurrence = nil
		return
	}

	rule, ok := m.rulesMap[*task.RecurrenceID]
	if !ok {
		return
	}

	schedule := rule.Schedule
	specificDates := make([]time.Time, len(schedule.SpecificDates))
	copy(specificDates, schedule.SpecificDates)
	schedule.SpecificDates = specificDates
	task.Recurrence = &schedule
}

func (m *memoryRepository) rules() []taskdomain.RecurrenceRule {
	result := make([]taskdomain.RecurrenceRule, 0, len(m.rulesMap))
	for _, rule := range m.rulesMap {
		result = append(result, *cloneRule(rule))
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func (m *memoryRepository) tasks() []taskdomain.Task {
	result := make([]taskdomain.Task, 0, len(m.tasksMap))
	for _, task := range m.tasksMap {
		result = append(result, *cloneTask(task))
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func (m *memoryRepository) taskByDueDate(date time.Time) *taskdomain.Task {
	for _, task := range m.tasksMap {
		if task.DueDate != nil && sameDate(*task.DueDate, date) {
			return cloneTask(task)
		}
	}
	return nil
}

func cloneTask(task *taskdomain.Task) *taskdomain.Task {
	if task == nil {
		return nil
	}

	copyTask := *task
	copyTask.DueDate = cloneTimePtr(task.DueDate)
	if task.RecurrenceID != nil {
		recurrenceID := *task.RecurrenceID
		copyTask.RecurrenceID = &recurrenceID
	}
	if task.Recurrence != nil {
		recurrence := *task.Recurrence
		recurrence.SpecificDates = append([]time.Time(nil), task.Recurrence.SpecificDates...)
		copyTask.Recurrence = &recurrence
	}

	return &copyTask
}

func cloneRule(rule *taskdomain.RecurrenceRule) *taskdomain.RecurrenceRule {
	if rule == nil {
		return nil
	}

	copyRule := *rule
	copyRule.NextRunDate = cloneTimePtr(rule.NextRunDate)
	copyRule.Schedule.SpecificDates = append([]time.Time(nil), rule.Schedule.SpecificDates...)
	return &copyRule
}

func cloneTimePtr(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copyValue := *value
	return &copyValue
}

func mustDate(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		t.Fatalf("parse date %q: %v", value, err)
	}
	return parsed.UTC()
}

func collectDueDates(tasks []taskdomain.Task) []time.Time {
	result := make([]time.Time, 0)
	for i := range tasks {
		if tasks[i].DueDate != nil {
			result = append(result, *tasks[i].DueDate)
		}
	}
	return result
}

func containsDate(values []time.Time, expected time.Time) bool {
	for i := range values {
		if sameDate(values[i], expected) {
			return true
		}
	}
	return false
}
