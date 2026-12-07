package middleware

import (
	"net/http"
	"strings"

	"presenti/internal/utils"

	"github.com/gin-gonic/gin"
)

// Context keys populated by AuthMiddleware.
const (
	ContextUserID = "userID"
	ContextRole   = "role"
)

func AuthMiddleware(utilService *utils.UtilService) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")

		parts := strings.Fields(authHeader)

		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": "Missing or invalid authorization header",
			})
			return
		}

		claims, err := utilService.ValidateAccessToken(parts[1])
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": "Invalid or expired access token",
			})
			return
		}

		c.Set(ContextUserID, claims.UserID)
		c.Set(ContextRole, claims.Role)

		c.Next()
	}
}

// RequireRole gates a route on the account role carried by the access token.
// Organization-scoped authority is always re-checked against the membership
// row inside the service layer; this is a coarse pre-filter only.
func RequireRole(roles ...string) gin.HandlerFunc {
	allowed := make(map[string]struct{}, len(roles))
	for _, role := range roles {
		allowed[role] = struct{}{}
	}

	return func(c *gin.Context) {
		role, _ := c.Get(ContextRole)

		roleValue, ok := role.(string)
		if !ok || roleValue == "" {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"error": "This action requires a different account type",
			})
			return
		}

		if _, ok := allowed[roleValue]; !ok {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"error": "This action requires a different account type",
			})
			return
		}

		c.Next()
	}
}
