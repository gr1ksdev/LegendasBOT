package controllers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
)

func TestAuthorizeScheduleMediaPosse(t *testing.T) {
	schedule := &models.ScheduledPost{
		OwnerID:  42,
		PostData: `{"kind":"dashboard_post","mediaFileId":"fid","mediaType":"photo","mediaName":"foto.jpg"}`,
	}
	ref, status, err := authorizeScheduleMedia(schedule, 42)
	if err != nil || ref.FileID != "fid" || ref.Type != "photo" {
		t.Fatalf("dono deveria acessar: %+v status=%d err=%v", ref, status, err)
	}
	if _, status, err := authorizeScheduleMedia(schedule, 7); err == nil || status != http.StatusNotFound {
		t.Fatalf("outro usuário deveria ser 404 (sem oráculo): status=%d err=%v", status, err)
	}
	if _, status, err := authorizeScheduleMedia(schedule, 0); err == nil || status != http.StatusNotFound {
		t.Fatalf("sem usuário deveria ser 404 (sem oráculo): status=%d err=%v", status, err)
	}
	legacy := &models.ScheduledPost{
		OwnerID:  42,
		PostData: `{"media_file_id":"old","media_type":"video"}`,
	}
	ref, _, err = authorizeScheduleMedia(legacy, 42)
	if err != nil || ref.FileID != "old" || ref.Type != "video" {
		t.Fatalf("PostBuilder antigo deveria resolver: %+v err=%v", ref, err)
	}
	noMedia := &models.ScheduledPost{OwnerID: 42, PostData: `{"text":"oi"}`}
	if _, status, err := authorizeScheduleMedia(noMedia, 42); err == nil || status != http.StatusNotFound {
		t.Fatalf("sem mídia deveria ser 404: status=%d err=%v", status, err)
	}
}

func TestProxyScheduleMediaStreamRangeECache(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var gotRange string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRange = r.Header.Get("Range")
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Content-Range", "bytes 0-3/10")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("jpeg"))
	}))
	defer upstream.Close()

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/schedule/1/media", nil)
	ctx.Request.Header.Set("Range", "bytes=0-3")

	ref := scheduleMediaRef{FileID: "fid", Type: "photo", Name: "foto.jpg"}
	err := proxyScheduleMedia(ctx, upstream.Client(), upstream.URL+"/file/botTOKEN/photos/x.jpg", ref, "photos/x.jpg", `W/"u1"`)
	if err != nil {
		t.Fatalf("proxy falhou: %v", err)
	}
	if recorder.Code != http.StatusPartialContent || recorder.Body.String() != "jpeg" {
		t.Fatalf("resposta inesperada: %d %q", recorder.Code, recorder.Body.String())
	}
	if gotRange != "bytes=0-3" {
		t.Fatalf("Range não repassado: %q", gotRange)
	}
	if recorder.Header().Get("Cache-Control") != "private, max-age=86400" {
		t.Fatalf("cache privado ausente: %q", recorder.Header().Get("Cache-Control"))
	}
	if strings.Contains(recorder.Header().Get("Content-Disposition"), "TOKEN") {
		t.Fatal("token vazou no header")
	}

	// If-None-Match: 304 sem baixar de novo.
	recorder = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/schedule/1/media", nil)
	ctx.Request.Header.Set("If-None-Match", `W/"u1"`)
	if err := proxyScheduleMedia(ctx, upstream.Client(), upstream.URL+"/x", ref, "photos/x.jpg", `W/"u1"`); err != nil {
		t.Fatalf("304 falhou: %v", err)
	}
	if recorder.Code != http.StatusNotModified {
		t.Fatalf("esperado 304, veio %d", recorder.Code)
	}
}
