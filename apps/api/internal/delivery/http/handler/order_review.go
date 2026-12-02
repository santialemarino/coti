package handler

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/santialemarino/coti/apps/api/internal/domain"
)

func orderReview(c *gin.Context, versionID *uuid.UUID) (domain.OrderReview, error) {
	review := domain.OrderReview{VersionID: versionID}
	value := strings.TrimSpace(c.GetHeader("If-Match"))
	if value == "" {
		return review, domain.WithCode(domain.CodeOrderChanged, domain.ErrConflict)
	}
	if len(value) < 3 || value[0] != '"' || value[len(value)-1] != '"' {
		return review, fmt.Errorf("%w: If-Match must contain a quoted order revision", domain.ErrInvalidInput)
	}
	revision, err := strconv.ParseInt(value[1:len(value)-1], 10, 64)
	if err != nil || revision < 0 {
		return review, fmt.Errorf("%w: If-Match must contain a quoted order revision", domain.ErrInvalidInput)
	}
	review.Revision = &revision
	return review, nil
}
