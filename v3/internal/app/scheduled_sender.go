package app

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"go.uber.org/zap"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/channelpost"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/postbuilder"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/scheduling"
)

// scheduledSender envia posts agendados e agenda o auto-delete da mensagem.
type scheduledSender struct {
	executor   channelpost.NewPackSender
	builder    *postbuilder.Service
	autoDelete *scheduling.AutoDeleteRepository
	log        *zap.Logger
}

func (s scheduledSender) Send(ctx context.Context, job scheduling.Job) error {
	var post postbuilder.Post
	if err := json.Unmarshal(job.Payload, &post); err != nil {
		return fmt.Errorf("payload de agendamento inválido: %w", err)
	}

	preview := s.builder.Preview(&postbuilder.Session{Post: post})
	if preview.Empty() {
		return nil
	}

	var keyboard *channelpost.Keyboard
	if len(preview.Buttons) > 0 {
		keyboard = &channelpost.Keyboard{}
		for _, b := range preview.Buttons {
			keyboard.Rows = append(keyboard.Rows, []channelpost.KeyboardButton{{Label: b.Text, URL: b.URL}})
		}
	}

	var (
		messageID int
		err       error
	)
	if preview.MediaFileID != "" {
		messageID, err = s.executor.SendMedia(ctx, channelpost.MediaMessageRequest{
			ChatID:      job.ChannelID,
			MediaType:   preview.MediaType,
			MediaFileID: preview.MediaFileID,
			Caption:     preview.Text,
			ParseMode:   "HTML",
			Keyboard:    keyboard,
		})
	} else {
		messageID, err = s.executor.SendMessage(ctx, channelpost.MessageRequest{
			ChatID:    job.ChannelID,
			Text:      preview.Text,
			ParseMode: "HTML",
			Keyboard:  keyboard,
		})
	}
	if err != nil {
		return err
	}

	if job.AutoDeleteMin > 0 && messageID > 0 {
		at := time.Now().Add(time.Duration(job.AutoDeleteMin) * time.Minute)
		if err := s.autoDelete.Insert(ctx, job.ChannelID, messageID, at); err != nil {
			s.log.Warn("agendar auto-delete", zap.Error(err))
		}
	}
	return nil
}
