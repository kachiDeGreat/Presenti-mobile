package handlers

import (
	"errors"
	"log/slog"
	"net/http"

	"presenti/internal/middleware"
	"presenti/internal/models"
	"presenti/internal/services"

	"github.com/gin-gonic/gin"
)

// userID returns the authenticated account id set by AuthMiddleware.
func userID(c *gin.Context) string {
	value, exists := c.Get(middleware.ContextUserID)
	if !exists {
		return ""
	}

	id, _ := value.(string)
	return id
}

// writeServiceError maps a service error onto an HTTP response.
func writeServiceError(c *gin.Context, err error) {
	var windowErr *services.WindowError
	var faceRejected *services.FaceRejectedError

	switch {
	case errors.As(err, &faceRejected):
		message := faceRejected.Message
		if message == "" {
			message = "Face verification failed"
		}
		c.JSON(http.StatusUnprocessableEntity, gin.H{
			"error":  message,
			"reason": faceRejected.Reason,
		})

	case errors.As(err, &windowErr):
		c.JSON(http.StatusUnprocessableEntity, gin.H{
			"error": windowErr.Error(),
		})

	case errors.Is(err, services.ErrOrganizationNotFound),
		errors.Is(err, services.ErrMembershipNotFound),
		errors.Is(err, services.ErrDepartmentUnknown):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})

	case errors.Is(err, services.ErrOrganizationCodeTaken),
		errors.Is(err, services.ErrAlreadyMember),
		errors.Is(err, services.ErrAlreadyInOrganization),
		errors.Is(err, services.ErrAlreadyPunchedToday),
		errors.Is(err, services.ErrAlreadySignedOut):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})

	case errors.Is(err, services.ErrNotOrganizationAdmin),
		errors.Is(err, services.ErrMembershipInactive):
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})

	case errors.Is(err, services.ErrOutsideGeofence),
		errors.Is(err, services.ErrDeviceBoundToOther),
		errors.Is(err, services.ErrDeviceNotBound),
		errors.Is(err, services.ErrNotPunchedToday),
		errors.Is(err, services.ErrPresenceUnconfigured),
		errors.Is(err, services.ErrInvalidCoordinates),
		errors.Is(err, services.ErrWindowClosed):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})

	case errors.Is(err, services.ErrInvalidOrganizationCode),
		errors.Is(err, services.ErrInvalidVerificationMode),
		errors.Is(err, models.ErrScheduleInvalid),
		errors.Is(err, services.ErrInvalidCountry),
		errors.Is(err, services.ErrInvalidTimezone),
		errors.Is(err, services.ErrInvalidRadius),
		errors.Is(err, services.ErrInvalidMembershipStatus),
		errors.Is(err, services.ErrFacePhotoRequired),
		errors.Is(err, services.ErrFacePhotoTooLarge),
		errors.Is(err, services.ErrInvalidMemberName),
		errors.Is(err, services.ErrUnknownShift),
		errors.Is(err, services.ErrShiftAssignmentNotAllowed),
		errors.Is(err, services.ErrFaceInvalidEvidence),
		errors.Is(err, services.ErrFaceChallengeInvalid),
		errors.Is(err, services.ErrFaceChallengeExpired),
		errors.Is(err, services.ErrFaceInvalidPurpose):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})

	case errors.Is(err, services.ErrFaceEvidenceTooLarge):
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": err.Error()})

	case errors.Is(err, services.ErrFaceChallengeConsumed):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})

	case errors.Is(err, services.ErrFaceJobNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})

	case errors.Is(err, services.ErrFaceNotEnrolled),
		errors.Is(err, services.ErrFaceVerificationInvalid),
		errors.Is(err, services.ErrFaceVerificationRequired):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})

	case errors.Is(err, services.ErrFaceInferenceFailed):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})

	default:
		slog.Error("request failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Something went wrong"})
	}
}
