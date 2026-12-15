package controllers

import (
	"strings"
	"testing"
	"time"

	coretypes "github.com/leirbagxis/FreddyBot/internal/core/types"
	channelpost "github.com/leirbagxis/FreddyBot/internal/telegram/events/channelPost"
)

func TestScheduleOptionsFromRequest(t *testing.T) {
	past := time.Now().Add(-time.Hour).Format(time.RFC3339)
	if _, err := scheduleOptionsFromRequest(&coretypes.PostScheduleRequest{
		Type: "once", ScheduledAt: past,
	}); err == nil {
		t.Fatal("once no passado deveria ser 400")
	}
	future := time.Now().Add(time.Hour).Format(time.RFC3339)
	opts, err := scheduleOptionsFromRequest(&coretypes.PostScheduleRequest{
		Type: "once", ScheduledAt: future,
	})
	if err != nil || opts.ScheduleType != "once" || opts.ScheduledAt == nil {
		t.Fatalf("once futuro deveria passar: %+v err=%v", opts, err)
	}
	weekday := 3
	opts, err = scheduleOptionsFromRequest(&coretypes.PostScheduleRequest{
		Type: "weekly", ScheduleTime: "09:30", Weekday: &weekday,
	})
	if err != nil || len(opts.ScheduleDays) != 1 || opts.ScheduleDays[0] != 3 {
		t.Fatalf("weekly deveria virar scheduleDays [3]: %+v err=%v", opts, err)
	}
	if _, err := scheduleOptionsFromRequest(&coretypes.PostScheduleRequest{
		Type: "weekly", ScheduleTime: "09:30",
	}); err == nil {
		t.Fatal("weekly sem weekday deveria ser recusado")
	}
	if _, err := scheduleOptionsFromRequest(&coretypes.PostScheduleRequest{
		Type: "interval",
	}); err == nil {
		t.Fatal("tipo fora do contrato deveria ser recusado")
	}
}

func TestHashPublishMediaNaoConsome(t *testing.T) {
	media := &channelpost.PublishMedia{
		Kind: "photo", Filename: "foto.jpg", Reader: strings.NewReader("jpeg-fake"),
	}
	hash1, err := hashPublishMedia(media)
	if err != nil || hash1 == "" {
		t.Fatalf("hash falhou: %q err=%v", hash1, err)
	}
	// Reader continua legível do início para o staging.
	buf := make([]byte, 9)
	if _, err := media.Reader.Read(buf); err != nil || string(buf) != "jpeg-fake" {
		t.Fatalf("reader deveria estar rebobinado: %q err=%v", buf, err)
	}
}
