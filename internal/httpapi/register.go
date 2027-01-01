package httpapi

import (
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/CxyDDUp/KnowFlow/internal/identity"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
)

const maxRegisterBody = 4 << 10

type registerRequest struct {
	Username string `json:"username" binding:"required"`
}

type registerResponse struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	CreatedAt time.Time `json:"created_at"`
}

type registerJSON struct{}

func (registerJSON) Name() string {
	return "register-json"
}

func (registerJSON) Bind(
	r *http.Request,
	dst any,
) error {

	body, err := io.ReadAll(r.Body)

	if err != nil {
		return err
	}

	err = jsonv2.Unmarshal(
		body,
		dst,
		jsonv2.RejectUnknownMembers(true),
	)

	if err != nil {
		return err
	}

	if err := binding.Validator.ValidateStruct(dst); err != nil {
		return identity.ErrInvalidUsername
	}

	return nil
}

func acceptsRegisterJSON(r *http.Request) bool {

	values := r.Header.Values("Content-Type")

	if len(values) != 1 {
		return false
	}

	mediaType, params, err := mime.ParseMediaType(
		values[0],
	)

	if err != nil || mediaType != "application/json" {
		return false
	}

	charset, specified := params["charset"]

	return !specified ||
		strings.EqualFold(charset, "utf-8")
}

func (h handlers) register(c *gin.Context) {

	// 1. 校验媒体类型
	if !acceptsRegisterJSON(c.Request) {

		c.JSON(
			http.StatusUnsupportedMediaType,
			gin.H{"error": "unsupported_media_type"},
		)

		return
	}

	// 2. 限制请求体大小
	c.Request.Body = http.MaxBytesReader(
		c.Writer,
		c.Request.Body,
		maxRegisterBody,
	)

	// 3. JSON 绑定与校验
	var in registerRequest

	if err := c.ShouldBindWith(
		&in,
		registerJSON{},
	); err != nil {

		var tooLarge *http.MaxBytesError

		switch {

		case errors.As(err, &tooLarge):

			c.JSON(
				http.StatusRequestEntityTooLarge,
				gin.H{"error": "body_too_large"},
			)

		case errors.Is(err, identity.ErrInvalidUsername):

			c.JSON(
				http.StatusBadRequest,
				gin.H{"error": "invalid_username"},
			)

		default:

			c.JSON(
				http.StatusBadRequest,
				gin.H{"error": "invalid_json"},
			)
		}

		return
	}

	// 4. 设置业务调用超时时间
	ctx, cancel := context.WithTimeout(
		c.Request.Context(),
		time.Second,
	)

	defer cancel()

	if ctx.Err() != nil {

		c.JSON(
			http.StatusServiceUnavailable,
			gin.H{"error": "service_unavailable"},
		)

		return
	}

	// 5. 调用业务层执行注册
	u, err := h.users.Register(
		ctx,
		in.Username,
	)

	// 6. 将业务结果转换为 HTTP 响应
	switch {

	case err == nil:

		c.JSON(
			http.StatusCreated,
			registerResponse{
				ID:        strconv.FormatUint(u.ID, 10),
				Username:  u.Username,
				CreatedAt: u.CreatedAt.UTC(),
			},
		)

	case errors.Is(err, identity.ErrInvalidUsername):

		c.JSON(
			http.StatusBadRequest,
			gin.H{"error": "invalid_username"},
		)

	case errors.Is(err, identity.ErrUsernameTaken):

		c.JSON(
			http.StatusConflict,
			gin.H{"error": "username_taken"},
		)

	case errors.Is(err, context.Canceled),
		errors.Is(err, context.DeadlineExceeded), errors.Is(err, identity.ErrUnavailable):

		c.JSON(
			http.StatusServiceUnavailable,
			gin.H{"error": "service_unavailable"},
		)

	default:

		c.JSON(
			http.StatusInternalServerError,
			gin.H{"error": "internal_error"},
		)
	}
}
