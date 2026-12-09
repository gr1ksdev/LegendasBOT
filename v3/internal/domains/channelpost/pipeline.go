package channelpost

import (
	"context"
	"fmt"
)

// Stage é uma etapa do pipeline.
type Stage func(*Context) error

// Pipeline executa estágios em ordem.
type Pipeline struct {
	name   string
	stages []Stage
}

// NewPipeline monta um pipeline nomeado.
func NewPipeline(name string, stages ...Stage) *Pipeline {
	return &Pipeline{name: name, stages: stages}
}

// Execute roda todos os estágios, parando no primeiro erro ou quando o
// contexto pedir.
func (p *Pipeline) Execute(ctx *Context) error {
	for i, stage := range p.stages {
		if ctx.Stop {
			return nil
		}
		if err := stage(ctx); err != nil {
			ctx.Err = err
			return fmt.Errorf("pipeline %s: estágio %d: %w", p.name, i+1, err)
		}
	}
	return nil
}

// Context carrega o estado de um post durante o pipeline.
type Context struct {
	Ctx context.Context

	Post    Post
	Channel *Channel

	Permissions *PermissionResult

	// Transformação
	OriginalCaption      string
	FormattedText        string
	PostEntitiesJSON     string
	FinalEntities        string
	DisableLinkPreview   bool
	FinalButtons         []Button
	CustomButtonsApplied bool
	Keyboard             *Keyboard

	// Controle
	Stop       bool
	StopReason string
	Err        error
}

// context devolve o contexto da execução ou um vazio.
func (c *Context) context() context.Context {
	if c.Ctx != nil {
		return c.Ctx
	}
	return context.Background()
}

// PermissionResult é o resultado do cálculo de permissões.
type PermissionResult struct {
	CanEdit           bool
	CanAddButtons     bool
	CanAddReactions   bool
	CanUseLinkPreview bool
}
