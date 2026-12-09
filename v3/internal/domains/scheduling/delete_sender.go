package scheduling

import "context"

// MessageDeleter apaga uma mensagem de um chat.
type MessageDeleter interface {
	DeleteMessage(ctx context.Context, chatID int64, messageID int) error
}

// DeleteSender executa exclusões automáticas de posts.
type DeleteSender struct {
	deleter MessageDeleter
}

// NewDeleteSender cria o sender.
func NewDeleteSender(deleter MessageDeleter) DeleteSender {
	return DeleteSender{deleter: deleter}
}

// Send apaga a mensagem agendada.
func (d DeleteSender) Send(ctx context.Context, job Job) error {
	return d.deleter.DeleteMessage(ctx, job.ChannelID, job.MessageID)
}
