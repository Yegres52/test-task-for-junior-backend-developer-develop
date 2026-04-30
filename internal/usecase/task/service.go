package task

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	taskdomain "example.com/taskservice/internal/domain/task"
)

const (
	defaultGenerationWindowDays = 30
	recurrenceBatchLimit        = 200
)

type Service struct {
	repo                 Repository
	now                  func() time.Time
	generationWindowDays int
}

func NewService(repo Repository) *Service {
	return &Service{
		repo:                 repo,
		now:                  func() time.Time { return time.Now().UTC() },
		generationWindowDays: defaultGenerationWindowDays,
	}
}

func (s *Service) Create(ctx context.Context, input CreateInput) (*taskdomain.Task, error) {
	normalized, err := validateCreateInput(input, s.now())
	if err != nil {
		return nil, err
	}

	now := s.now()
	if normalized.Recurrence == nil {
		model := &taskdomain.Task{
			Title:       normalized.Title,
			Description: normalized.Description,
			Status:      normalized.Status,
			CreatedAt:   now,
			UpdatedAt:   now,
		}

		created, err := s.repo.Create(ctx, model)
		if err != nil {
			return nil, err
		}

		return created, nil
	}

	schedule := toDomainRecurrence(*normalized.Recurrence)
	rule := &taskdomain.RecurrenceRule{
		Title:       normalized.Title,
		Description: normalized.Description,
		Status:      normalized.Status,
		Schedule:    schedule,
		Active:      true,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	next := nextOccurrenceOnOrAfter(rule.Schedule, rule.Schedule.StartDate)
	if next == nil {
		return nil, fmt.Errorf("%w: no upcoming dates for recurrence", ErrInvalidInput)
	}
	rule.NextRunDate = next

	createdRule, err := s.repo.CreateRecurrenceRule(ctx, rule)
	if err != nil {
		return nil, err
	}

	today := currentDateInTimezone(now, createdRule.Schedule.Timezone)
	from := maxDate(today, createdRule.Schedule.StartDate)
	to := today.AddDate(0, 0, s.generationWindowDays)
	firstCreated, nextRunDate, err := s.generateTasksInWindow(ctx, *createdRule, from, to)
	if err != nil {
		return nil, err
	}

	if firstCreated == nil && nextRunDate != nil {
		firstCreated, nextRunDate, err = s.generateTasksInWindow(ctx, *createdRule, *nextRunDate, *nextRunDate)
		if err != nil {
			return nil, err
		}
	}

	if firstCreated == nil {
		return nil, fmt.Errorf("%w: failed to create recurring task instance", ErrInvalidInput)
	}

	active := nextRunDate != nil
	if err := s.repo.UpdateRecurrenceRuleNextRun(ctx, createdRule.ID, nextRunDate, active, s.now()); err != nil {
		return nil, err
	}

	return firstCreated, nil
}

func (s *Service) GenerateRecurringTasks(ctx context.Context) error {
	_, err := s.GenerateRecurringTasksWithStats(ctx)
	return err
}

func (s *Service) GenerateRecurringTasksWithStats(ctx context.Context) (GenerationStats, error) {
	stats := GenerationStats{}

	now := s.now()
	today := dateOnlyUTC(now)
	rules, err := s.repo.ListDueRecurrenceRules(ctx, today.AddDate(0, 0, 1), recurrenceBatchLimit)
	if err != nil {
		return stats, err
	}

	if len(rules) == 0 {
		return stats, nil
	}

	for i := range rules {
		rule := rules[i]
		if rule.NextRunDate == nil {
			continue
		}
		ruleToday := currentDateInTimezone(now, rule.Schedule.Timezone)
		if rule.NextRunDate.After(ruleToday) {
			continue
		}
		stats.ProcessedSeries++

		to := ruleToday.AddDate(0, 0, s.generationWindowDays)
		_, nextRunDate, err := s.generateTasksInWindow(ctx, rule, *rule.NextRunDate, to)
		if err != nil {
			return stats, err
		}

		active := nextRunDate != nil
		if err := s.repo.UpdateRecurrenceRuleNextRun(ctx, rule.ID, nextRunDate, active, s.now()); err != nil {
			return stats, err
		}
	}

	return stats, nil
}

func (s *Service) GetByID(ctx context.Context, id int64) (*taskdomain.Task, error) {
	if id <= 0 {
		return nil, fmt.Errorf("%w: id must be positive", ErrInvalidInput)
	}

	return s.repo.GetByID(ctx, id)
}

func (s *Service) Update(ctx context.Context, id int64, input UpdateInput) (*taskdomain.Task, error) {
	if id <= 0 {
		return nil, fmt.Errorf("%w: id must be positive", ErrInvalidInput)
	}

	normalized, err := validateUpdateInput(input, s.now())
	if err != nil {
		return nil, err
	}

	existing, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if normalized.Recurrence != nil && existing.RecurrenceID == nil {
		return nil, fmt.Errorf("%w: recurrence can be updated only for recurring tasks", ErrInvalidInput)
	}

	model := &taskdomain.Task{
		ID:          id,
		Title:       normalized.Title,
		Description: normalized.Description,
		Status:      normalized.Status,
		UpdatedAt:   s.now(),
	}

	updated, err := s.repo.Update(ctx, model)
	if err != nil {
		return nil, err
	}

	if normalized.Recurrence == nil {
		return updated, nil
	}

	schedule := toDomainRecurrence(*normalized.Recurrence)
	effectiveDate := currentDateInTimezone(s.now(), schedule.Timezone)
	if existing.DueDate != nil {
		effectiveDate = maxDate(effectiveDate, dateOnlyUTC(*existing.DueDate))
	}

	rule := &taskdomain.RecurrenceRule{
		ID:          *existing.RecurrenceID,
		Title:       normalized.Title,
		Description: normalized.Description,
		Status:      normalized.Status,
		Schedule:    schedule,
		Active:      true,
		UpdatedAt:   s.now(),
	}

	next := nextOccurrenceOnOrAfter(rule.Schedule, effectiveDate.AddDate(0, 0, 1))
	rule.NextRunDate = next
	if rule.NextRunDate == nil {
		rule.Active = false
	}

	_, err = s.repo.UpdateRecurrenceRule(ctx, rule)
	if err != nil {
		return nil, err
	}

	if err := s.repo.DeleteRecurrenceTasksAfterDate(ctx, *existing.RecurrenceID, effectiveDate); err != nil {
		return nil, err
	}

	if rule.Active && rule.NextRunDate != nil {
		to := currentDateInTimezone(s.now(), rule.Schedule.Timezone).AddDate(0, 0, s.generationWindowDays)
		if _, nextRunDate, err := s.generateTasksInWindow(ctx, *rule, *rule.NextRunDate, to); err != nil {
			return nil, err
		} else {
			active := nextRunDate != nil
			if err := s.repo.UpdateRecurrenceRuleNextRun(ctx, rule.ID, nextRunDate, active, s.now()); err != nil {
				return nil, err
			}
		}
	}

	refetched, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	return refetched, nil
}

func (s *Service) Delete(ctx context.Context, id int64) error {
	if id <= 0 {
		return fmt.Errorf("%w: id must be positive", ErrInvalidInput)
	}

	return s.repo.Delete(ctx, id)
}

func (s *Service) DeleteSeries(ctx context.Context, id int64) error {
	if id <= 0 {
		return fmt.Errorf("%w: id must be positive", ErrInvalidInput)
	}

	existing, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}

	if existing.RecurrenceID == nil {
		return fmt.Errorf("%w: task is not part of recurring series", ErrInvalidInput)
	}

	return s.repo.DeleteSeries(ctx, *existing.RecurrenceID)
}

func (s *Service) PauseSeries(ctx context.Context, id int64) error {
	if id <= 0 {
		return fmt.Errorf("%w: id must be positive", ErrInvalidInput)
	}

	existing, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if existing.RecurrenceID == nil {
		return fmt.Errorf("%w: task is not part of recurring series", ErrInvalidInput)
	}

	return s.repo.UpdateRecurrenceRuleNextRun(ctx, *existing.RecurrenceID, nil, false, s.now())
}

func (s *Service) ResumeSeries(ctx context.Context, id int64) error {
	if id <= 0 {
		return fmt.Errorf("%w: id must be positive", ErrInvalidInput)
	}

	existing, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if existing.RecurrenceID == nil || existing.Recurrence == nil {
		return fmt.Errorf("%w: task is not part of recurring series", ErrInvalidInput)
	}

	now := s.now()
	schedule := *existing.Recurrence
	from := currentDateInTimezone(now, schedule.Timezone)
	nextRun := nextOccurrenceOnOrAfter(schedule, from)
	if nextRun == nil {
		return fmt.Errorf("%w: no upcoming dates for recurrence", ErrInvalidInput)
	}

	if err := s.repo.UpdateRecurrenceRuleNextRun(ctx, *existing.RecurrenceID, nextRun, true, now); err != nil {
		return err
	}

	rule := taskdomain.RecurrenceRule{
		ID:          *existing.RecurrenceID,
		Title:       existing.Title,
		Description: existing.Description,
		Status:      existing.Status,
		Schedule:    schedule,
	}

	to := from.AddDate(0, 0, s.generationWindowDays)
	_, updatedNextRun, err := s.generateTasksInWindow(ctx, rule, *nextRun, to)
	if err != nil {
		return err
	}

	active := updatedNextRun != nil
	return s.repo.UpdateRecurrenceRuleNextRun(ctx, *existing.RecurrenceID, updatedNextRun, active, s.now())
}

func (s *Service) List(ctx context.Context) ([]taskdomain.Task, error) {
	return s.repo.List(ctx)
}

func (s *Service) generateTasksInWindow(ctx context.Context, rule taskdomain.RecurrenceRule, from, to time.Time) (*taskdomain.Task, *time.Time, error) {
	from = maxDate(dateOnlyUTC(from), rule.Schedule.StartDate)
	to = dateOnlyUTC(to)
	if to.Before(from) {
		to = from
	}

	occurrences := recurrenceDatesBetween(rule.Schedule, from, to)
	if len(occurrences) == 0 {
		return nil, nextOccurrenceOnOrAfter(rule.Schedule, from), nil
	}

	var firstCreated *taskdomain.Task
	recurrenceID := rule.ID
	for i := range occurrences {
		due := occurrences[i]
		now := s.now()
		model := &taskdomain.Task{
			Title:        rule.Title,
			Description:  rule.Description,
			Status:       rule.Status,
			DueDate:      &due,
			RecurrenceID: &recurrenceID,
			CreatedAt:    now,
			UpdatedAt:    now,
		}

		created, inserted, err := s.repo.CreateIfNotExists(ctx, model)
		if err != nil {
			return nil, nil, err
		}

		if inserted && firstCreated == nil {
			firstCreated = created
		}
	}

	nextRun := nextOccurrenceAfter(rule.Schedule, occurrences[len(occurrences)-1])
	return firstCreated, nextRun, nil
}

func validateCreateInput(input CreateInput, now time.Time) (CreateInput, error) {
	input.Title = strings.TrimSpace(input.Title)
	input.Description = strings.TrimSpace(input.Description)

	if input.Title == "" {
		return CreateInput{}, fmt.Errorf("%w: title is required", ErrInvalidInput)
	}

	if input.Status == "" {
		input.Status = taskdomain.StatusNew
	}

	if !input.Status.Valid() {
		return CreateInput{}, fmt.Errorf("%w: invalid status", ErrInvalidInput)
	}

	if input.Recurrence != nil {
		normalizedRecurrence, err := normalizeRecurrenceInput(*input.Recurrence, now)
		if err != nil {
			return CreateInput{}, err
		}
		input.Recurrence = &normalizedRecurrence
	}

	return input, nil
}

func validateUpdateInput(input UpdateInput, now time.Time) (UpdateInput, error) {
	input.Title = strings.TrimSpace(input.Title)
	input.Description = strings.TrimSpace(input.Description)

	if input.Title == "" {
		return UpdateInput{}, fmt.Errorf("%w: title is required", ErrInvalidInput)
	}

	if !input.Status.Valid() {
		return UpdateInput{}, fmt.Errorf("%w: invalid status", ErrInvalidInput)
	}

	if input.Recurrence != nil {
		normalizedRecurrence, err := normalizeRecurrenceInput(*input.Recurrence, now)
		if err != nil {
			return UpdateInput{}, err
		}
		input.Recurrence = &normalizedRecurrence
	}

	return input, nil
}

func normalizeRecurrenceInput(input RecurrenceInput, now time.Time) (RecurrenceInput, error) {
	if !input.Type.Valid() {
		return RecurrenceInput{}, fmt.Errorf("%w: invalid recurrence type", ErrInvalidInput)
	}

	timezone, loc, err := normalizeTimezone(input.Timezone)
	if err != nil {
		return RecurrenceInput{}, fmt.Errorf("%w: invalid recurrence timezone", ErrInvalidInput)
	}
	input.Timezone = timezone

	startDate := dateOnlyInLocation(now, loc)
	if input.StartDate != nil {
		d := dateOnlyUTC(*input.StartDate)
		input.StartDate = &d
		startDate = d
	}

	switch input.Type {
	case taskdomain.RecurrenceTypeDaily:
		if input.EveryNDays < 1 {
			return RecurrenceInput{}, fmt.Errorf("%w: every_n_days must be >= 1", ErrInvalidInput)
		}
	case taskdomain.RecurrenceTypeMonthlyDay:
		if input.DayOfMonth < 1 || input.DayOfMonth > 30 {
			return RecurrenceInput{}, fmt.Errorf("%w: day_of_month must be from 1 to 30", ErrInvalidInput)
		}
	case taskdomain.RecurrenceTypeDates:
		if len(input.SpecificDates) == 0 {
			return RecurrenceInput{}, fmt.Errorf("%w: specific_dates are required", ErrInvalidInput)
		}

		normalized := make([]time.Time, 0, len(input.SpecificDates))
		for i := range input.SpecificDates {
			normalized = append(normalized, dateOnlyUTC(input.SpecificDates[i]))
		}

		sort.Slice(normalized, func(i, j int) bool {
			return normalized[i].Before(normalized[j])
		})

		deduplicated := normalized[:0]
		for i := range normalized {
			if i == 0 || !sameDate(normalized[i], normalized[i-1]) {
				deduplicated = append(deduplicated, normalized[i])
			}
		}

		hasUpcoming := false
		for i := range deduplicated {
			if !deduplicated[i].Before(startDate) {
				hasUpcoming = true
				break
			}
		}
		if !hasUpcoming {
			return RecurrenceInput{}, fmt.Errorf("%w: specific_dates must include today or future date", ErrInvalidInput)
		}

		input.SpecificDates = deduplicated
	case taskdomain.RecurrenceTypeParity:
		if !input.MonthParity.Valid() {
			return RecurrenceInput{}, fmt.Errorf("%w: month_parity must be even or odd", ErrInvalidInput)
		}
	}

	if input.StartDate == nil {
		input.StartDate = &startDate
	}

	return input, nil
}

func recurrenceDatesBetween(schedule taskdomain.Recurrence, from, to time.Time) []time.Time {
	from = maxDate(dateOnlyUTC(from), schedule.StartDate)
	to = dateOnlyUTC(to)
	if to.Before(from) {
		return nil
	}

	switch schedule.Type {
	case taskdomain.RecurrenceTypeDaily:
		return dailyOccurrences(schedule.StartDate, schedule.EveryNDays, from, to)
	case taskdomain.RecurrenceTypeMonthlyDay:
		return monthlyDayOccurrences(schedule.StartDate, schedule.DayOfMonth, from, to)
	case taskdomain.RecurrenceTypeDates:
		result := make([]time.Time, 0)
		for i := range schedule.SpecificDates {
			d := dateOnlyUTC(schedule.SpecificDates[i])
			if d.Before(from) {
				continue
			}
			if d.After(to) {
				break
			}
			result = append(result, d)
		}
		return result
	case taskdomain.RecurrenceTypeParity:
		result := make([]time.Time, 0)
		targetEven := schedule.MonthParity == taskdomain.MonthParityEven
		for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
			isEvenDay := day.Day()%2 == 0
			if isEvenDay == targetEven {
				result = append(result, day)
			}
		}
		return result
	default:
		return nil
	}
}

func nextOccurrenceOnOrAfter(schedule taskdomain.Recurrence, from time.Time) *time.Time {
	from = maxDate(dateOnlyUTC(from), schedule.StartDate)

	switch schedule.Type {
	case taskdomain.RecurrenceTypeDaily:
		d := nextDailyOccurrenceOnOrAfter(schedule.StartDate, schedule.EveryNDays, from)
		return &d
	case taskdomain.RecurrenceTypeMonthlyDay:
		return nextMonthlyDayOccurrenceOnOrAfter(schedule.StartDate, schedule.DayOfMonth, from)
	case taskdomain.RecurrenceTypeDates:
		for i := range schedule.SpecificDates {
			d := dateOnlyUTC(schedule.SpecificDates[i])
			if !d.Before(from) {
				return &d
			}
		}
		return nil
	case taskdomain.RecurrenceTypeParity:
		targetEven := schedule.MonthParity == taskdomain.MonthParityEven
		for i := 0; i < 3; i++ {
			d := from.AddDate(0, 0, i)
			isEvenDay := d.Day()%2 == 0
			if isEvenDay == targetEven {
				copy := d
				return &copy
			}
		}
		return nil
	default:
		return nil
	}
}

func nextOccurrenceAfter(schedule taskdomain.Recurrence, after time.Time) *time.Time {
	return nextOccurrenceOnOrAfter(schedule, dateOnlyUTC(after).AddDate(0, 0, 1))
}

func dailyOccurrences(start time.Time, step int, from, to time.Time) []time.Time {
	first := nextDailyOccurrenceOnOrAfter(start, step, from)
	result := make([]time.Time, 0)
	for day := first; !day.After(to); day = day.AddDate(0, 0, step) {
		result = append(result, day)
	}
	return result
}

func nextDailyOccurrenceOnOrAfter(start time.Time, step int, from time.Time) time.Time {
	start = dateOnlyUTC(start)
	from = dateOnlyUTC(from)
	if !from.After(start) {
		return start
	}

	deltaDays := int(from.Sub(start).Hours() / 24)
	if deltaDays%step == 0 {
		return from
	}

	nextStep := deltaDays + (step - deltaDays%step)
	return start.AddDate(0, 0, nextStep)
}

func monthlyDayOccurrences(start time.Time, dayOfMonth int, from, to time.Time) []time.Time {
	start = dateOnlyUTC(start)
	from = maxDate(dateOnlyUTC(from), start)
	to = dateOnlyUTC(to)

	result := make([]time.Time, 0)
	monthCursor := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.UTC)
	for !monthCursor.After(to) {
		candidate := monthlyCandidate(monthCursor.Year(), monthCursor.Month(), dayOfMonth)
		if candidate != nil && !candidate.Before(from) && !candidate.After(to) {
			result = append(result, *candidate)
		}
		monthCursor = monthCursor.AddDate(0, 1, 0)
	}

	return result
}

func nextMonthlyDayOccurrenceOnOrAfter(start time.Time, dayOfMonth int, from time.Time) *time.Time {
	start = dateOnlyUTC(start)
	from = maxDate(dateOnlyUTC(from), start)

	monthCursor := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 240; i++ {
		candidate := monthlyCandidate(monthCursor.Year(), monthCursor.Month(), dayOfMonth)
		if candidate != nil && !candidate.Before(from) {
			return candidate
		}
		monthCursor = monthCursor.AddDate(0, 1, 0)
	}

	return nil
}

func monthlyCandidate(year int, month time.Month, day int) *time.Time {
	lastDay := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if day > lastDay {
		return nil
	}

	candidate := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	return &candidate
}

func toDomainRecurrence(input RecurrenceInput) taskdomain.Recurrence {
	startDate := dateOnlyUTC(time.Now().UTC())
	if input.StartDate != nil {
		startDate = dateOnlyUTC(*input.StartDate)
	}
	timezone := "UTC"
	if input.Timezone != "" {
		timezone = input.Timezone
	}

	specificDates := make([]time.Time, len(input.SpecificDates))
	copy(specificDates, input.SpecificDates)

	return taskdomain.Recurrence{
		Type:          input.Type,
		EveryNDays:    input.EveryNDays,
		DayOfMonth:    input.DayOfMonth,
		MonthParity:   input.MonthParity,
		SpecificDates: specificDates,
		Timezone:      timezone,
		StartDate:     startDate,
	}
}

func sameDate(left, right time.Time) bool {
	l := dateOnlyUTC(left)
	r := dateOnlyUTC(right)
	return l.Equal(r)
}

func dateOnlyUTC(value time.Time) time.Time {
	year, month, day := value.UTC().Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func dateOnlyInLocation(value time.Time, loc *time.Location) time.Time {
	year, month, day := value.In(loc).Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func currentDateInTimezone(now time.Time, timezone string) time.Time {
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return dateOnlyUTC(now)
	}
	return dateOnlyInLocation(now, loc)
}

func normalizeTimezone(value string) (string, *time.Location, error) {
	timezone := strings.TrimSpace(value)
	if timezone == "" {
		timezone = "UTC"
	}

	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return "", nil, err
	}

	return loc.String(), loc, nil
}

func maxDate(left, right time.Time) time.Time {
	if left.After(right) {
		return left
	}
	return right
}
