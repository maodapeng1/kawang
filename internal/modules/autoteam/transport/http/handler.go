package http

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/dujiao-next/internal/modules/autoteam/application"
	autoteamcontract "github.com/dujiao-next/internal/modules/autoteam/contract"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/gin-gonic/gin"
)

// Handler internal API for auto-team.
type Handler struct {
	svc *application.Service
}

func NewHandler(svc *application.Service) *Handler {
	return &Handler{svc: svc}
}

func (h *Handler) auth(c *gin.Context) error {
	token := extractBearer(c.GetHeader("Authorization"))
	return h.svc.ValidateInternalSecret(token)
}

func (h *Handler) ListMailboxes(c *gin.Context) {
	if err := h.auth(c); err != nil {
		writeAutoteamError(c, err)
		return
	}
	afterID, _ := strconv.ParseUint(c.Query("after_id"), 10, 64)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))
	items, err := h.svc.ListMailboxPool(uint(afterID), limit)
	if err != nil {
		writeAutoteamError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) GetMailboxByEmail(c *gin.Context) {
	if err := h.auth(c); err != nil {
		writeAutoteamError(c, err)
		return
	}
	email := c.Query("email")
	item, err := h.svc.GetMailboxByEmail(email)
	if err != nil {
		writeAutoteamError(c, err)
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *Handler) ReserveMailbox(c *gin.Context) {
	if err := h.auth(c); err != nil {
		writeAutoteamError(c, err)
		return
	}
	var body struct {
		CardSecretID uint   `json:"card_secret_id"`
		Email        string `json:"email"`
		Holder       string `json:"holder"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		response.ErrorWithHTTPStatus(c, http.StatusBadRequest, response.CodeBadRequest, err.Error())
		return
	}
	result, err := h.svc.ReserveRegistration(autoteamcontract.ReserveRegistrationInput{
		CardSecretID: body.CardSecretID, Email: body.Email, Holder: body.Holder,
	})
	if err != nil {
		writeAutoteamError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *Handler) ReleaseMailbox(c *gin.Context) {
	if err := h.auth(c); err != nil {
		writeAutoteamError(c, err)
		return
	}
	var body struct {
		CardSecretID uint   `json:"card_secret_id"`
		Email        string `json:"email"`
		Holder       string `json:"holder"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		response.ErrorWithHTTPStatus(c, http.StatusBadRequest, response.CodeBadRequest, err.Error())
		return
	}
	if err := h.svc.ReleaseRegistration(autoteamcontract.ReleaseRegistrationInput{
		CardSecretID: body.CardSecretID, Email: body.Email, Holder: body.Holder,
	}); err != nil {
		writeAutoteamError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handler) WriteMailboxRefreshToken(c *gin.Context) {
	if err := h.auth(c); err != nil {
		writeAutoteamError(c, err)
		return
	}
	var body struct {
		CardSecretID        uint   `json:"card_secret_id"`
		Email               string `json:"email"`
		MailboxRefreshToken string `json:"mailbox_refresh_token"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		response.ErrorWithHTTPStatus(c, http.StatusBadRequest, response.CodeBadRequest, err.Error())
		return
	}
	if err := h.svc.WriteMailboxRefreshToken(autoteamcontract.WriteMailboxRefreshTokenInput{
		CardSecretID: body.CardSecretID, Email: body.Email, MailboxRefreshToken: body.MailboxRefreshToken,
	}); err != nil {
		writeAutoteamError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *Handler) Reclassify(c *gin.Context) {
	if err := h.auth(c); err != nil {
		writeAutoteamError(c, err)
		return
	}
	var body struct {
		CardSecretID    uint   `json:"card_secret_id"`
		Holder          string `json:"holder"`
		Outcome         string `json:"outcome"`
		GPTPassword     string `json:"gpt_password"`
		GPTRefreshToken string `json:"gpt_refresh_token"`
		TotpSecret      string `json:"totp_secret"`
		PickupAddress   string `json:"pickup_address"` // deprecated alias for totp_secret
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		response.ErrorWithHTTPStatus(c, http.StatusBadRequest, response.CodeBadRequest, err.Error())
		return
	}
	totp := strings.TrimSpace(body.TotpSecret)
	if totp == "" {
		totp = strings.TrimSpace(body.PickupAddress)
	}
	report, err := h.svc.Reclassify(autoteamcontract.ReclassifyInput{
		CardSecretID: body.CardSecretID, Holder: body.Holder, Outcome: body.Outcome,
		GPTPassword: body.GPTPassword, GPTRefreshToken: body.GPTRefreshToken, TotpSecret: totp,
	})
	if err != nil {
		writeAutoteamError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "report": report})
}

func writeAutoteamError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, application.ErrUnauthorized):
		response.ErrorWithHTTPStatus(c, http.StatusUnauthorized, response.CodeUnauthorized, "unauthorized")
	case errors.Is(err, application.ErrDisabled):
		response.ErrorWithHTTPStatus(c, http.StatusServiceUnavailable, response.CodeInternal, "autoteam integration disabled")
	case errors.Is(err, application.ErrNotFound):
		response.ErrorWithHTTPStatus(c, http.StatusNotFound, response.CodeNotFound, "not found")
	case errors.Is(err, application.ErrInvalidInput):
		response.ErrorWithHTTPStatus(c, http.StatusBadRequest, response.CodeBadRequest, "invalid input")
	case errors.Is(err, application.ErrAlreadySold), errors.Is(err, application.ErrConflict), errors.Is(err, application.ErrHolderMismatch):
		response.ErrorWithHTTPStatus(c, http.StatusConflict, response.CodeBadRequest, err.Error())
	default:
		response.ErrorWithHTTPStatus(c, http.StatusInternalServerError, response.CodeInternal, err.Error())
	}
}

func extractBearer(header string) string {
	const prefix = "Bearer "
	if len(header) < len(prefix) || header[:len(prefix)] != prefix {
		return ""
	}
	return header[len(prefix):]
}