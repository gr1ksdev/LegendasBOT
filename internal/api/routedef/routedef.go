// Package routedef é o registro declarativo das rotas da API.
//
// Cada pacote de controllers expõe Routes(...) devolvendo suas rotas;
// internal/api/routes itera a lista e registra no Gin aplicando os
// middlewares de cada Scope. Este pacote é folha (só Gin) para os
// controllers poderem declarar rotas sem importar routes (ciclo).
//
// A ORDEM da lista importa para os middlewares de grupo: o Gin aplica
// Use() só às rotas registradas depois dele. A lista reproduz a ordem
// histórica (públicas → protegidas → canal → admin) e routes.go
// aplica cada middleware na primeira rota do escopo. Rota nova entra
// no bloco do escopo dela; o teste de contrato OpenAPI
// (internal/api/openapi_contract_test.go) trava o conjunto de rotas.
package routedef

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// Scope é o grupo/middleware da rota.
type Scope int

const (
	// ScopeRoot registra na raiz do engine, fora de /api (health).
	ScopeRoot Scope = iota
	// ScopePublic registra em /api sem auth (login, log de cliente).
	ScopePublic
	// ScopeProtected registra em /api atrás do JWT.
	ScopeProtected
	// ScopeChannel registra em /api/channel/:channelId atrás do JWT
	// e do AuthorizeChannel. Path é relativo ao grupo ("" = o canal).
	ScopeChannel
	// ScopeAdmin registra em /api/admin atrás do JWT e do
	// RequireRole(admin/owner). Path é relativo ao grupo.
	ScopeAdmin
)

// Route é uma rota declarativa. Handlers pode ter middleware extra
// antes do handler final (ex.: rate limit estrito do login).
type Route struct {
	Method   string
	Path     string
	Scope    Scope
	Handlers []gin.HandlerFunc
}

func route(method string, scope Scope, path string, handlers ...gin.HandlerFunc) Route {
	return Route{Method: method, Path: path, Scope: scope, Handlers: handlers}
}

// GET, POST, PUT, PATCH e DELETE montam rotas do escopo dado.

func GET(scope Scope, path string, handlers ...gin.HandlerFunc) Route {
	return route(http.MethodGet, scope, path, handlers...)
}

func POST(scope Scope, path string, handlers ...gin.HandlerFunc) Route {
	return route(http.MethodPost, scope, path, handlers...)
}

func PUT(scope Scope, path string, handlers ...gin.HandlerFunc) Route {
	return route(http.MethodPut, scope, path, handlers...)
}

func PATCH(scope Scope, path string, handlers ...gin.HandlerFunc) Route {
	return route(http.MethodPatch, scope, path, handlers...)
}

func DELETE(scope Scope, path string, handlers ...gin.HandlerFunc) Route {
	return route(http.MethodDelete, scope, path, handlers...)
}
