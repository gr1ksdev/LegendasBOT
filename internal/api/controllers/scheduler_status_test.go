package controllers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	apperrors "github.com/leirbagxis/FreddyBot/pkg/errors"
)

// Status inválido é 400, nunca 200 no-op.
func TestUpdateScheduleStatusInvalidIs400(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctrl := NewSchedulerController(Deps{})
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPut, "/api/schedule/x/status",
		strings.NewReader(`{"status":"explodido"}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Params = gin.Params{{Key: "id", Value: "x"}}
	ctx.Set("userID", int64(1))

	ctrl.UpdateStatus(ctx)

	if len(ctx.Errors) != 1 {
		t.Fatalf("erros = %v, quer 1 erro 400", ctx.Errors)
	}
	appErr, ok := ctx.Errors[0].Err.(*apperrors.AppError)
	if !ok || appErr.Code != http.StatusBadRequest {
		t.Fatalf("erro = %v, quer AppError 400", ctx.Errors[0].Err)
	}
	if recorder.Code == http.StatusOK && len(ctx.Errors) == 0 {
		t.Fatal("status inválido respondeu 200 no-op")
	}
}
