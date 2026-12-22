package handlers

import (
	"net/http"
	"time"

	"presenti/internal/models"
	"presenti/internal/services"

	"github.com/gin-gonic/gin"
)

type AttendanceHandler struct {
	attendanceService *services.AttendanceService
}

func NewAttendanceHandler(
	attendanceService *services.AttendanceService,
) *AttendanceHandler {
	return &AttendanceHandler{attendanceService: attendanceService}
}

type ClockInRequest struct {
	OrganizationID    string   `json:"organization_id" binding:"omitempty,uuid"`
	ClientPunchID     string   `json:"client_punch_id" binding:"omitempty,max=128"`
	Latitude          *float64 `json:"latitude" binding:"omitempty,min=-90,max=90"`
	Longitude         *float64 `json:"longitude" binding:"omitempty,min=-180,max=180"`
	BSSID             string   `json:"bssid" binding:"omitempty,max=32"`
	DeviceID          string   `json:"device_id" binding:"omitempty,max=128"`
	PunchedAt         string   `json:"punched_at" binding:"omitempty"`
	BiometricVerified bool     `json:"biometric_verified"`
	// Deprecated client claims: kept for legacy orgs that disable face
	// verification; never authoritative when face verification is required.
	FaceVerified       bool     `json:"face_verified"`
	FaceConfidence     *float64 `json:"face_confidence" binding:"omitempty,min=0,max=1"`
	FaceVerificationID string   `json:"face_verification_id" binding:"omitempty,uuid"`
}

// ClockIn godoc
//
// @Summary      Clock in
// @Description  Verifies presence (router BSSID or GPS geofence), enforces the shift window and records the punch. Replaying the same client_punch_id is a no-op.
// @Tags         Attendance
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request body ClockInRequest true "Punch evidence"
// @Success      201 {object} models.AttendanceResponse "Punch recorded"
// @Failure      400 {object} map[string]string "Invalid request"
// @Failure      409 {object} map[string]string "Already clocked in today"
// @Failure      422 {object} map[string]string "Outside perimeter or attendance window closed"
// @Router       /attendance/clock-in [post]
func (h *AttendanceHandler) ClockIn(c *gin.Context) {
	var req ClockInRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	input, err := toPunchInput(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "punched_at must be an RFC3339 timestamp"})
		return
	}

	record, err := h.attendanceService.ClockIn(
		c.Request.Context(),
		userID(c),
		input,
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusCreated, record.ToResponse())
}

type ClockOutRequest struct {
	OrganizationID string   `json:"organization_id" binding:"omitempty,uuid"`
	ClientPunchID  string   `json:"client_punch_id" binding:"omitempty,max=128"`
	Latitude       *float64 `json:"latitude" binding:"omitempty,min=-90,max=90"`
	Longitude      *float64 `json:"longitude" binding:"omitempty,min=-180,max=180"`
	BSSID          string   `json:"bssid" binding:"omitempty,max=32"`
	DeviceID       string   `json:"device_id" binding:"omitempty,max=128"`
	SignedOutAt    string   `json:"signed_out_at" binding:"omitempty"`
}

// ClockOut godoc
//
// @Summary      Clock out
// @Description  Verifies presence and closes today's attendance record.
// @Tags         Attendance
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request body ClockOutRequest true "Sign-out evidence"
// @Success      200 {object} models.AttendanceResponse "Sign-out recorded"
// @Failure      404 {object} map[string]string "No punch found for today"
// @Failure      409 {object} map[string]string "Already signed out"
// @Failure      422 {object} map[string]string "Outside perimeter or sign-out not open"
// @Router       /attendance/clock-out [post]
func (h *AttendanceHandler) ClockOut(c *gin.Context) {
	var req ClockOutRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	signedOutAt, err := parseOptionalTime(req.SignedOutAt)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "signed_out_at must be an RFC3339 timestamp"})
		return
	}

	record, err := h.attendanceService.ClockOut(
		c.Request.Context(),
		userID(c),
		services.SignOutInput{
			OrganizationID: req.OrganizationID,
			ClientPunchID:  req.ClientPunchID,
			Latitude:       req.Latitude,
			Longitude:      req.Longitude,
			BSSID:          req.BSSID,
			DeviceID:       req.DeviceID,
			SignedOutAt:    signedOutAt,
		},
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, record.ToResponse())
}

type SyncRequest struct {
	Punches []ClockInRequest `json:"punches" binding:"required,max=100"`
}

// SyncPunches godoc
//
// @Summary      Flush offline punches
// @Description  Replays queued punches captured offline. Duplicates are skipped, not failed.
// @Tags         Attendance
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request body SyncRequest true "Queued punches"
// @Success      200 {object} services.SyncResult "Flush summary"
// @Failure      400 {object} map[string]string "Invalid request"
// @Router       /attendance/sync [post]
func (h *AttendanceHandler) Sync(c *gin.Context) {
	var req SyncRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	punches := make([]services.PunchInput, 0, len(req.Punches))
	for _, punch := range req.Punches {
		input, err := toPunchInput(punch)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "punched_at must be an RFC3339 timestamp"})
			return
		}

		punches = append(punches, input)
	}

	result, err := h.attendanceService.SyncPunches(
		c.Request.Context(),
		userID(c),
		punches,
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, result)
}

// Today godoc
//
// @Summary      Today's punch
// @Description  Returns today's attendance record for the authenticated worker.
// @Tags         Attendance
// @Produce      json
// @Security     BearerAuth
// @Param        organization_id query string false "Organization ID"
// @Success      200 {object} models.AttendanceResponse "Punch"
// @Failure      404 {object} map[string]string "No punch today"
// @Router       /attendance/today [get]
func (h *AttendanceHandler) Today(c *gin.Context) {
	record, err := h.attendanceService.Today(
		c.Request.Context(),
		userID(c),
		c.Query("organization_id"),
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	if record == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "no punch recorded today"})
		return
	}

	c.JSON(http.StatusOK, record.ToResponse())
}

// MyAttendance godoc
//
// @Summary      My attendance history
// @Description  Returns the authenticated worker's attendance history for an organization.
// @Tags         Attendance
// @Produce      json
// @Security     BearerAuth
// @Param        organization_id query string false "Organization ID"
// @Success      200 {object} map[string]interface{} "Attendance records"
// @Router       /attendance/mine [get]
func (h *AttendanceHandler) Mine(c *gin.Context) {
	records, err := h.attendanceService.ListForSelf(
		c.Request.Context(),
		userID(c),
		c.Query("organization_id"),
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"records": toAttendanceResponses(records),
		"total":   len(records),
	})
}

// OrganizationAttendance godoc
//
// @Summary      Organization attendance
// @Description  Returns attendance for an organization, for a single day or a date range (admin only).
// @Tags         Attendance
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "Organization ID"
// @Param        date query string false "Service date (YYYY-MM-DD)"
// @Param        from query string false "Range start (YYYY-MM-DD)"
// @Param        to query string false "Range end (YYYY-MM-DD)"
// @Success      200 {object} map[string]interface{} "Attendance records"
// @Failure      400 {object} map[string]string "Invalid date"
// @Failure      403 {object} map[string]string "Not an organization admin"
// @Router       /organizations/{id}/attendance [get]
func (h *AttendanceHandler) OrganizationAttendance(c *gin.Context) {
	organizationID := c.Param("id")

	dateParam := c.Query("date")
	fromParam := c.Query("from")
	toParam := c.Query("to")

	var (
		records []*models.Attendance
		err     error
	)

	if dateParam != "" {
		serviceDate, parseErr := time.Parse("2006-01-02", dateParam)
		if parseErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "date must be YYYY-MM-DD"})
			return
		}

		records, err = h.attendanceService.ListForOrgDay(
			c.Request.Context(),
			organizationID,
			userID(c),
			serviceDate,
		)
	} else {
		from := time.Now().UTC().Truncate(24 * time.Hour)
		to := from

		if fromParam != "" {
			parsed, parseErr := time.Parse("2006-01-02", fromParam)
			if parseErr != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "from must be YYYY-MM-DD"})
				return
			}

			from = parsed
		}

		if toParam != "" {
			parsed, parseErr := time.Parse("2006-01-02", toParam)
			if parseErr != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "to must be YYYY-MM-DD"})
				return
			}

			to = parsed
		}

		records, err = h.attendanceService.ListForOrgRange(
			c.Request.Context(),
			organizationID,
			userID(c),
			from,
			to,
		)
	}

	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"records": toAttendanceResponses(records),
		"total":   len(records),
	})
}

func toPunchInput(req ClockInRequest) (services.PunchInput, error) {
	punchedAt, err := parseOptionalTime(req.PunchedAt)
	if err != nil {
		return services.PunchInput{}, err
	}

	return services.PunchInput{
		OrganizationID:     req.OrganizationID,
		ClientPunchID:      req.ClientPunchID,
		Latitude:           req.Latitude,
		Longitude:          req.Longitude,
		BSSID:              req.BSSID,
		DeviceID:           req.DeviceID,
		PunchedAt:          punchedAt,
		BiometricVerified:  req.BiometricVerified,
		FaceVerified:       req.FaceVerified,
		FaceConfidence:     req.FaceConfidence,
		FaceVerificationID: req.FaceVerificationID,
	}, nil
}

func parseOptionalTime(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}

	return time.Parse(time.RFC3339, value)
}

func toAttendanceResponses(records []*models.Attendance) []models.AttendanceResponse {
	responses := make([]models.AttendanceResponse, 0, len(records))
	for _, record := range records {
		responses = append(responses, record.ToResponse())
	}

	return responses
}
