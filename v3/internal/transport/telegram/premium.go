package telegram

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
)

const (
	invoicePayloadPrefix = "premium_sub:"
	premiumPeriod        = 30 * 24 * time.Hour
	premiumDefaultPrice  = 80
)

// PremiumCommand envia a invoice de assinatura no privado (/premium).
func (h *Handlers) PremiumCommand(ctx context.Context, msg *gotgbot.Message) error {
	if msg.Chat.Type != "private" || msg.From == nil {
		return nil
	}

	price := premiumDefaultPrice
	if h.BasePrice != nil {
		price = h.BasePrice(ctx)
	}

	payload := fmt.Sprintf("%s%d:%d", invoicePayloadPrefix, msg.From.Id, time.Now().Unix())
	prices := []gotgbot.LabeledPrice{{
		Label:  "Assinatura Premium (30 dias)",
		Amount: int64(price),
	}}

	_, err := h.Bot.SendInvoiceWithContext(ctx, msg.Chat.Id,
		"LegendasBOT Premium",
		"30 dias de assinatura premium: conta gerenciada, canais extras e mais.",
		payload, "XTR", prices, &gotgbot.SendInvoiceOpts{})
	return err
}

// PreCheckout valida e aprova a invoice antes do pagamento.
func (h *Handlers) PreCheckout(ctx context.Context, pcq *gotgbot.PreCheckoutQuery) error {
	if !strings.HasPrefix(pcq.InvoicePayload, invoicePayloadPrefix) {
		_, err := h.Bot.AnswerPreCheckoutQueryWithContext(ctx, pcq.Id, false,
			&gotgbot.AnswerPreCheckoutQueryOpts{ErrorMessage: "Invoice inválida."})
		return err
	}

	_, err := h.Bot.AnswerPreCheckoutQueryWithContext(ctx, pcq.Id, true, &gotgbot.AnswerPreCheckoutQueryOpts{})
	return err
}

// SuccessfulPayment ativa a assinatura depois do pagamento em Stars.
func (h *Handlers) SuccessfulPayment(ctx context.Context, msg *gotgbot.Message) error {
	sp := msg.SuccessfulPayment
	if sp == nil || !strings.HasPrefix(sp.InvoicePayload, invoicePayloadPrefix) || msg.From == nil {
		return nil
	}
	if h.Subscriptions == nil {
		return fmt.Errorf("serviço de assinaturas não configurado")
	}

	if _, err := h.Subscriptions.Activate(ctx, msg.From.Id, "stars", sp.TelegramPaymentChargeId, "premium_base", premiumPeriod); err != nil {
		return err
	}

	return h.sendText(ctx, msg.Chat.Id, "✅ Pagamento confirmado! Sua assinatura premium está ativa por 30 dias.")
}
