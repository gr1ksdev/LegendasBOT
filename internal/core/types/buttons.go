package types

// ButtonCreateRequest e o pedido de criacao de um botao de legenda.
// Vive no core (nao na API) porque os services o consomem; a API
// re-exporta via alias em internal/api/types, com o mesmo JSON.
type ButtonCreateRequest struct {
	NameButton string `json:"nameButton" binding:"required"`
	ButtonURL  string `json:"buttonUrl,omitempty"`
	Style      string `json:"style,omitempty"`
}

type ButtonPosition struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type ButtonLayoutItem struct {
	ID string `json:"buttonId" binding:"required"`
	// Posição exata na grade (x = coluna, y = linha). Opcionais:
	// clientes antigos mandam só o buttonId e a posição vem dos
	// índices da grade; com x/y, buracos na grade são preservados.
	PositionX *int `json:"positionX,omitempty"`
	PositionY *int `json:"positionY,omitempty"`
}

type UpdateLayoutRequest struct {
	Layout [][]ButtonLayoutItem `json:"layout" binding:"required"`
}
