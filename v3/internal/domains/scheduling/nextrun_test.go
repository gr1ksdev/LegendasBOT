package scheduling

import (
	"testing"
	"time"
)

func TestNextRun(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC) // quarta-feira

	t.Run("once nao recorre", func(t *testing.T) {
		if _, ok := NextRun(Job{ScheduleType: "once"}, now); ok {
			t.Error("once não deveria recorrer")
		}
	})

	t.Run("intervalo", func(t *testing.T) {
		next, ok := NextRun(Job{IntervalMin: 30}, now)
		if !ok || !next.Equal(now.Add(30*time.Minute)) {
			t.Errorf("next = %v, %v", next, ok)
		}
	})

	t.Run("diário", func(t *testing.T) {
		next, ok := NextRun(Job{ScheduleType: "daily"}, now)
		if !ok || !next.Equal(now.Add(24*time.Hour)) {
			t.Errorf("next = %v, %v", next, ok)
		}
	})

	t.Run("dias da semana no horário da janela", func(t *testing.T) {
		// quinta (4) e sexta (5) às 18:30; agora é quarta 12:00 -> quinta 18:30
		next, ok := NextRun(Job{ScheduleType: "weekly", RepeatDays: []int{4, 5}, WindowStart: "18:30"}, now)
		if !ok {
			t.Fatal("esperava recorrência")
		}
		want := time.Date(2026, 12, 10, 18, 30, 0, 0, time.UTC)
		if !next.Equal(want) {
			t.Errorf("next = %v, quer %v", next, want)
		}
	})

	t.Run("repeat_until no passado", func(t *testing.T) {
		if _, ok := NextRun(Job{ScheduleType: "daily", RepeatUntil: now.Add(-time.Hour)}, now); ok {
			t.Error("não deveria recorrer após repeat_until")
		}
	})

	t.Run("próxima passaria do repeat_until", func(t *testing.T) {
		if _, ok := NextRun(Job{ScheduleType: "daily", RepeatUntil: now.Add(time.Hour)}, now); ok {
			t.Error("próxima execução passaria do limite")
		}
	})
}
