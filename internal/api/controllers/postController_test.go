package controllers

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestPublishMediaKind(t *testing.T) {
	cases := []struct{ filename, contentType, want string }{
		{"foto.jpg", "image/jpeg", "photo"},
		{"foto.png", "application/octet-stream", "photo"},
		{"video.mp4", "video/mp4", "video"},
		{"clip.mov", "", "video"},
		{"anim.gif", "image/gif", "document"},
		{"doc.pdf", "application/pdf", "document"},
		{"sem-extensao", "", "document"},
	}
	for _, tc := range cases {
		if got := publishMediaKind(tc.filename, tc.contentType); got != tc.want {
			t.Errorf("publishMediaKind(%q, %q) = %q, quer %q", tc.filename, tc.contentType, got, tc.want)
		}
	}
}

func TestParsePublishRequestMultipart(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("payload", `{"text":"Oi","useChannelCaptionButtons":true,"reactionsEnabled":true,"reactions":["❤️"]}`)
	part, err := writer.CreateFormFile("media", "foto.jpg")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("jpeg-fake"))
	_ = writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/channel/-1001/post", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = req

	parsed, media, cleanup, err := parsePublishRequest(ctx)
	if cleanup != nil {
		defer cleanup()
	}
	if err != nil {
		t.Fatalf("parse falhou: %v", err)
	}
	if parsed.Text != "Oi" || !parsed.UseChannelCaptionButtons || len(parsed.Reactions) != 1 {
		t.Fatalf("payload inesperado: %+v", parsed)
	}
	if media == nil || media.Kind != "photo" || media.Filename != "foto.jpg" {
		t.Fatalf("mídia inesperada: %+v", media)
	}
}

func TestParsePublishRequestSemPayload(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("outro", "x")
	_ = writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/channel/-1001/post", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = req

	_, _, cleanup, err := parsePublishRequest(ctx)
	if cleanup != nil {
		defer cleanup()
	}
	if err == nil {
		t.Fatal("multipart sem payload deveria ser recusado")
	}
}
