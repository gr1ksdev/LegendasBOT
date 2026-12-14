// Package registry é o registro declarativo dos handlers do Telegram.
//
// Cada pacote de handler expõe Registrations(container, session)
// devolvendo suas entradas; o loader (internal/telegram) junta todas,
// valida, ordena por Order e registra no BotHandler.
//
// ORDEM IMPORTA: o telegohandler casa o PRIMEIRO handler cujos
// predicates passam, na ordem de registro. Order é a prioridade de
// matching (menor = tenta antes) e reproduz exatamente a ordem que o
// loader manual tinha. Ao adicionar handler novo, escolha um Order
// entre os vizinhos certos (há folga de 10 entre eles) e atualize o
// teste de ordem em internal/telegram — ele trava a sequência.
//
// Scope reproduz os grupos do loader manual: grupo é criado no
// BotHandler na posição do primeiro handler do escopo (o telegohandler
// enfileira o grupo na criação), então escopo novo também é decisão
// de ordem, não só de organização.
package registry

import (
	"fmt"
	"sort"

	"github.com/mymmrac/telego/telegohandler"
)

// Scope é o grupo de matching do handler.
type Scope int

const (
	// ScopeRoot registra direto no BotHandler.
	ScopeRoot Scope = iota
	// ScopeAddChannel é o grupo AnyMyChatMember com middleware
	// CheckAddBot (fluxo de adicionar o bot a um canal).
	ScopeAddChannel
	// ScopeAdmin é o grupo matchAdminOrOwner dos comandos admin.
	ScopeAdmin
	// ScopeAdminInfo é o segundo grupo matchAdminOrOwner, só do
	// /info — separado porque no loader manual ele era criado depois
	// dos comandos admin; fundir os dois mudaria a posição do /info
	// em relação aos handlers seguintes.
	ScopeAdminInfo
)

// Kind distingue os três tipos de handler do telegohandler.
type Kind int

const (
	KindHandler Kind = iota
	KindInlineQuery
	KindChosenInlineResult
)

// Registration é uma entrada declarativa de handler.
type Registration struct {
	Order int
	// Name identifica o handler no teste de ordem e em logs de
	// depuração. Formato: "command:start", "callback:config:", etc.
	Name       string
	Scope      Scope
	Kind       Kind
	Handler    telegohandler.Handler
	Inline     telegohandler.InlineQueryHandler
	Chosen     telegohandler.ChosenInlineResultHandler
	Predicates []telegohandler.Predicate
}

// SessionPredicates são os predicates de sessão ativa que dependem do
// cache e por isso são construídos pelo loader, não pelos pacotes.
// Handler de sessão nova = campo novo aqui + predicate no loader.
type SessionPredicates struct {
	AwaitingSeparator      telegohandler.Predicate
	AwaitingTransferAccess telegohandler.Predicate
	AwaitingCaption        telegohandler.Predicate
	PostBuilder            telegohandler.Predicate
}

// Handler monta uma entrada de handler comum (comando, callback, evento).
func Handler(order int, name string, scope Scope, h telegohandler.Handler, predicates ...telegohandler.Predicate) Registration {
	return Registration{Order: order, Name: name, Scope: scope, Kind: KindHandler, Handler: h, Predicates: predicates}
}

// Inline monta uma entrada de inline query.
func Inline(order int, name string, h telegohandler.InlineQueryHandler, predicates ...telegohandler.Predicate) Registration {
	return Registration{Order: order, Name: name, Scope: ScopeRoot, Kind: KindInlineQuery, Inline: h, Predicates: predicates}
}

// Chosen monta uma entrada de chosen inline result.
func Chosen(order int, name string, h telegohandler.ChosenInlineResultHandler, predicates ...telegohandler.Predicate) Registration {
	return Registration{Order: order, Name: name, Scope: ScopeRoot, Kind: KindChosenInlineResult, Chosen: h, Predicates: predicates}
}

// ValidateSorted valida unicidade de Order/Name e handler não-nulo, e
// devolve as entradas ordenadas por Order (cópia; não mexe na entrada).
func ValidateSorted(regs []Registration) ([]Registration, error) {
	orders := make(map[int]string, len(regs))
	names := make(map[string]bool, len(regs))
	for _, r := range regs {
		if r.Name == "" {
			return nil, fmt.Errorf("registro com Order %d sem Name", r.Order)
		}
		if prev, dup := orders[r.Order]; dup {
			return nil, fmt.Errorf("Order %d duplicado: %s e %s", r.Order, prev, r.Name)
		}
		orders[r.Order] = r.Name
		if names[r.Name] {
			return nil, fmt.Errorf("Name duplicado: %s", r.Name)
		}
		names[r.Name] = true
		switch r.Kind {
		case KindHandler:
			if r.Handler == nil {
				return nil, fmt.Errorf("%s: Handler nil", r.Name)
			}
		case KindInlineQuery:
			if r.Inline == nil {
				return nil, fmt.Errorf("%s: Inline nil", r.Name)
			}
		case KindChosenInlineResult:
			if r.Chosen == nil {
				return nil, fmt.Errorf("%s: Chosen nil", r.Name)
			}
		default:
			return nil, fmt.Errorf("%s: Kind inválido %d", r.Name, r.Kind)
		}
		for _, p := range r.Predicates {
			if p == nil {
				return nil, fmt.Errorf("%s: predicate nil", r.Name)
			}
		}
	}
	sorted := make([]Registration, len(regs))
	copy(sorted, regs)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Order < sorted[j].Order })
	return sorted, nil
}
