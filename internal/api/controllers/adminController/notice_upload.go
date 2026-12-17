package admincontroller

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/controllers"
	channelpost "github.com/leirbagxis/FreddyBot/internal/telegram/events/channelPost"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
)

// Upload de mídia do broadcast (Painel Admin): mesmo multipart do
// compositor do "+" — campo payload (JSON do NoticeRequest) +
// campo media (arquivo opcional). Limites iguais aos do publicar:
// foto ≤10MB, vídeo/arquivo ≤50MB (tetos do Bot API p/ upload).
const (
	maxNoticePhotoBytes   = 10 << 20
	maxNoticeMediaBytes   = 50 << 20
	noticeMultipartMemory = 8 << 20
)

// parseNoticeRequest lê o notice em JSON puro (legado) ou
// multipart com arquivo. Devolve também a mídia e o cleanup dos
// temporários do multipart.
func parseNoticeRequest(ctx *gin.Context) (NoticeRequest, *channelpost.PublishMedia, func(), error) {
	var notice NoticeRequest
	contentType := ctx.ContentType()
	if contentType == "application/json" {
		if err := ctx.ShouldBindJSON(&notice); err != nil {
			return notice, nil, nil, errors.BadRequest("Dados inválidos")
		}
		return notice, nil, nil, nil
	}
	if !strings.HasPrefix(contentType, "multipart/form-data") {
		return notice, nil, nil, errors.BadRequest("Envie multipart/form-data (payload + media) ou JSON")
	}
	if err := ctx.Request.ParseMultipartForm(noticeMultipartMemory); err != nil {
		return notice, nil, nil, errors.BadRequest("Não foi possível ler o envio: " + err.Error())
	}
	cleanup := func() {
		if ctx.Request.MultipartForm != nil {
			_ = ctx.Request.MultipartForm.RemoveAll()
		}
	}
	payload := ctx.PostForm("payload")
	if strings.TrimSpace(payload) == "" {
		return notice, nil, cleanup, errors.BadRequest("Campo payload é obrigatório")
	}
	if err := json.Unmarshal([]byte(payload), &notice); err != nil {
		return notice, nil, cleanup, errors.BadRequest("Payload inválido: " + err.Error())
	}
	file, header, err := ctx.Request.FormFile("media")
	if err != nil {
		if err == http.ErrMissingFile {
			return notice, nil, cleanup, nil
		}
		return notice, nil, cleanup, errors.BadRequest("Não foi possível ler a mídia enviada")
	}
	kind := controllers.PublishMediaKind(header.Filename, header.Header.Get("Content-Type"))
	// Magic bytes mandam: extensão/MIME declarados não decidem o
	// tipo que entra no Telegram (foto disfarçada de executável e
	// vice-versa). Tipo reconhecido pela assinatura sobrescreve o
	// declarado; desconhecido vai como documento.
	if sniffed, serr := sniffNoticeMediaKind(file); serr == nil && sniffed != "" {
		kind = sniffed
	}
	limit := int64(maxNoticeMediaBytes)
	label := "vídeo/arquivo"
	if kind == "photo" {
		limit = maxNoticePhotoBytes
		label = "foto"
	}
	if header.Size > limit {
		_ = file.Close()
		return notice, nil, cleanup, errors.New(http.StatusRequestEntityTooLarge,
			fmt.Sprintf("Arquivo muito grande: máximo de %d MB para %s", limit>>20, label))
	}
	fullCleanup := func() {
		_ = file.Close()
		cleanup()
	}
	return notice, &channelpost.PublishMedia{
		Kind:     kind,
		Filename: filepath.Base(header.Filename),
		Reader:   file,
	}, fullCleanup, nil
}

// sniffNoticeMediaKind lê os primeiros bytes e classifica pela
// assinatura do arquivo, voltando o leitor ao início. Devolve ""
// quando a assinatura não é de mídia conhecida (documento).
func sniffNoticeMediaKind(file io.ReadSeeker) (string, error) {
	head := make([]byte, 512)
	n, err := io.ReadFull(file, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return "", err
	}
	head = head[:n]
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	return noticeKindFromMagic(head), nil
}

func noticeKindFromMagic(head []byte) string {
	switch {
	case bytes.HasPrefix(head, []byte{0xFF, 0xD8, 0xFF}): // JPEG
		return "photo"
	case bytes.HasPrefix(head, []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}): // PNG
		return "photo"
	case len(head) >= 12 && string(head[0:4]) == "RIFF" && string(head[8:12]) == "WEBP":
		return "photo"
	case bytes.HasPrefix(head, []byte("GIF87a")), bytes.HasPrefix(head, []byte("GIF89a")):
		return "document" // GIF como arquivo preserva a animação
	case len(head) >= 12 && string(head[4:8]) == "ftyp": // MP4/MOV/M4V
		return "video"
	case bytes.HasPrefix(head, []byte{0x1A, 0x45, 0xDF, 0xA3}): // WebM/MKV (EBML)
		return "video"
	case len(head) >= 12 && string(head[0:4]) == "RIFF" && string(head[8:12]) == "AVI ":
		return "video"
	}
	return ""
}
