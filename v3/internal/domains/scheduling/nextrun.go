package scheduling

import (
	"strconv"
	"strings"
	"time"
)

// NextRun calcula a próxima execução de um agendamento recorrente.
// ok=false quando ele é único ou já passou do repeat_until.
func NextRun(job Job, now time.Time) (time.Time, bool) {
	if !job.RepeatUntil.IsZero() && !now.Before(job.RepeatUntil) {
		return time.Time{}, false
	}

	var next time.Time
	switch {
	case job.IntervalMin > 0:
		next = now.Add(time.Duration(job.IntervalMin) * time.Minute)
	case len(job.RepeatDays) > 0:
		next = nextDayIn(now, job.RepeatDays, job.WindowStart)
	case job.ScheduleType == "once":
		return time.Time{}, false
	default:
		next = now.Add(24 * time.Hour)
	}

	if !job.RepeatUntil.IsZero() && next.After(job.RepeatUntil) {
		return time.Time{}, false
	}
	return next, true
}

// nextDayIn busca o próximo dia (1=segunda ... 7=domingo) permitido,
// no horário windowStart ("HH:MM") ou mantendo a hora atual.
func nextDayIn(now time.Time, days []int, windowStart string) time.Time {
	hour, minute := now.Hour(), now.Minute()
	if windowStart != "" {
		if h, m, ok := parseClock(windowStart); ok {
			hour, minute = h, m
		}
	}

	for i := 1; i <= 8; i++ {
		candidate := now.AddDate(0, 0, i)
		candidate = time.Date(candidate.Year(), candidate.Month(), candidate.Day(), hour, minute, 0, 0, now.Location())
		if containsDay(days, isoWeekday(candidate)) {
			return candidate
		}
	}
	return now.Add(24 * time.Hour)
}

func parseClock(s string) (hour, minute int, ok bool) {
	parts := strings.Split(s, ":")
	if len(parts) != 2 {
		return 0, 0, false
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, false
	}
	return h, m, true
}

func isoWeekday(t time.Time) int {
	wd := int(t.Weekday())
	if wd == 0 {
		return 7
	}
	return wd
}

func containsDay(days []int, day int) bool {
	for _, d := range days {
		if d == day {
			return true
		}
	}
	return false
}
