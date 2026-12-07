package handlers

import (
	"errors"
	"net/http"

	"presenti/internal/services"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

type UserHandler struct {
	userService *services.UserService
}

func NewUserHandler(userService *services.UserService) *UserHandler {
	return &UserHandler{
		userService: userService,
	}
}

// GetMe godoc
// @Summary      Get authenticated user
// @Description  Returns the caller's account and the organization they belong to (if any).
// @Tags         Users
// @Produce      json
// @Security     BearerAuth
// @Success      200 {object} map[string]interface{} "Account and organization"
// @Failure      401 {object} map[string]string "Unauthorized or invalid access token"
// @Failure      403 {object} map[string]string "Account unavailable"
// @Failure      500 {object} map[string]string "Internal server error"
// @Router       /users/me [get]
func (h *UserHandler) GetMe(c *gin.Context) {
	identity, err := h.userService.GetContext(c.Request.Context(), userID(c))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
			return
		}

		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to retrieve user",
		})
		return
	}

	user := identity.User

	if !user.Active || !user.Verified {
		c.JSON(http.StatusForbidden, gin.H{
			"error": "Account is unavailable",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"user": gin.H{
			"id":           user.ID,
			"first_name":   user.FirstName,
			"last_name":    user.LastName,
			"full_name":    user.FullName(),
			"email":        user.Email,
			"phone_number": user.PhoneNumber,
			"role":         user.Role,
			"verified":     user.Verified,
			"created_at":   user.CreatedAt,
		},
		"organization": organizationSummary(identity),
	})
}

// organizationSummary is null when the caller has not joined or created an
// organization yet, so the client can route to onboarding.
func organizationSummary(identity *services.UserContext) any {
	if identity.Membership == nil || identity.Organization == nil {
		return nil
	}

	return gin.H{
		"id":           identity.Organization.ID,
		"churchCode":   identity.Organization.Code,
		"churchName":   identity.Organization.Name,
		"branchName":   identity.Organization.Branch,
		"role":         identity.Membership.Role,
		"status":       identity.Membership.Status,
		"membershipId": identity.Membership.ID,
	}
}
