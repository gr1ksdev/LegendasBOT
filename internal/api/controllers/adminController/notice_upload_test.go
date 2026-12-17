package admincontroller

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestValidateNoticeDeleteAfter(t *testing.T) {
	// 48h com usuários: permitido (limite do Telegram no privado).
	n := validNotice()
	n.DeleteAfterMinutes = 2880
	if msg := validateNotice(n); msg != "" {
		t.Fatalf("2880 com usuários recusado: %s", msg)
	}
	// Acima de 48h com usuários no alcance: 400.
	for _, target := range []string{"users", "all", "single", "user_ids"} {
		n = validNotice()
		n.Target = target
		n.TargetID = 1
		n.TargetIDs = []int64{1}
		n.DeleteAfterMinutes = 2881
		if msg := validateNotice(n); msg == "" {
			t.Fatalf("2881 com target=%s aceito", target)
		}
	}
	// Só canais libera acima de 48h.
	for _, target := range []string{"channels", "channel_ids"} {
		n = validNotice()
		n.Target = target
		n.TargetIDs = []int64{-1001}
		n.DeleteAfterMinutes = 10080
		if msg := validateNotice(n); msg != "" {
			t.Fatalf("10080 com target=%s recusado: %s", target, msg)
		}
	}
	// Negativo e acima do teto de 30 dias: 400.
	n = validNotice()
	n.DeleteAfterMinutes = -1
	if msg := validateNotice(n); msg == "" {
		t.Fatal("deleteAfterMinutes negativo aceito")
	}
	n = validNotice()
	n.Target = "channels"
	n.DeleteAfterMinutes = maxNoticeDeleteAfterMinutes + 1
	if msg := validateNotice(n); msg == "" {
		t.Fatal("deleteAfterMinutes acima do teto aceito")
	}
	// document é mediaType válido (upload de arquivo).
	n = validNotice()
	n.ImageUrl = "file-id"
	n.MediaType = "document"
	if msg := validateNotice(n); msg != "" {
		t.Fatalf("document recusado: %s", msg)
	}
}

func noticeMultipartCtx(t *testing.T, payload, filename, contentType string, content []byte) *gin.Context {
	t.Helper()
	gin.SetMode(gin.TestMode)
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if err := w.WriteField("payload", payload); err != nil {
		t.Fatal(err)
	}
	if filename != "" {
		h := make(textproto.MIMEHeader)
		h.Set("Content-Disposition", `form-data; name="media"; filename="`+filename+`"`)
		h.Set("Content-Type", contentType)
		part, err := w.CreatePart(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/admin/notice", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = req
	return ctx
}

func TestParseNoticeRequestMultipart(t *testing.T) {
	ctx := noticeMultipartCtx(t,
		`{"message":"oi","target":"channels","deleteAfterMinutes":60}`,
		"foto.jpg", "image/jpeg", []byte("fake-jpeg"))
	notice, media, cleanup, err := parseNoticeRequest(ctx)
	if cleanup != nil {
		defer cleanup()
	}
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if notice.DeleteAfterMinutes != 60 || notice.Target != "channels" {
		t.Fatalf("notice = %+v", notice)
	}
	if media == nil || media.Kind != "photo" || media.Filename != "foto.jpg" {
		t.Fatalf("media = %+v", media)
	}

	// Vídeo e arquivo genérico.
	for filename, ct := range map[string][2]string{
		"v.mp4":   {"video/mp4", "video"},
		"doc.pdf": {"application/pdf", "document"},
	} {
		ctx := noticeMultipartCtx(t, `{"message":"oi","target":"users"}`, filename, ct[0], []byte("x"))
		_, media, cleanup, err := parseNoticeRequest(ctx)
		if cleanup != nil {
			defer cleanup()
		}
		if err != nil || media == nil || media.Kind != ct[1] {
			t.Fatalf("%s: media=%+v err=%v", filename, media, err)
		}
	}

	// Sem arquivo: só payload.
	ctx = noticeMultipartCtx(t, `{"message":"oi","target":"users"}`, "", "", nil)
	_, media, cleanup, err = parseNoticeRequest(ctx)
	if cleanup != nil {
		defer cleanup()
	}
	if err != nil || media != nil {
		t.Fatalf("sem mídia: media=%+v err=%v", media, err)
	}
}

func TestParseNoticeRequestUploadTooLarge(t *testing.T) {
	// Foto acima de 10MB: 413 antes de qualquer staging.
	big := bytes.Repeat([]byte("a"), maxNoticePhotoBytes+1)
	ctx := noticeMultipartCtx(t, `{"message":"oi","target":"users"}`, "foto.jpg", "image/jpeg", big)
	_, _, cleanup, err := parseNoticeRequest(ctx)
	if cleanup != nil {
		defer cleanup()
	}
	if err == nil || !strings.Contains(err.Error(), "muito grande") {
		t.Fatalf("foto gigante aceita: err=%v", err)
	}

	// Vídeo acima de 50MB: 413.
	big = bytes.Repeat([]byte("a"), maxNoticeMediaBytes+1)
	ctx = noticeMultipartCtx(t, `{"message":"oi","target":"users"}`, "v.mp4", "video/mp4", big)
	_, _, cleanup, err = parseNoticeRequest(ctx)
	if cleanup != nil {
		defer cleanup()
	}
	if err == nil || !strings.Contains(err.Error(), "muito grande") {
		t.Fatalf("vídeo gigante aceito: err=%v", err)
	}
}

func TestParseNoticeRequestJSONLegado(t *testing.T) {
	gin.SetMode(gin.TestMode)
	req := httptest.NewRequest(http.MethodPost, "/api/admin/notice",
		strings.NewReader(`{"message":"oi","target":"users","deleteAfterMinutes":30}`))
	req.Header.Set("Content-Type", "application/json")
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = req
	notice, media, _, err := parseNoticeRequest(ctx)
	if err != nil || media != nil || notice.DeleteAfterMinutes != 30 {
		t.Fatalf("notice=%+v media=%+v err=%v", notice, media, err)
	}
}
