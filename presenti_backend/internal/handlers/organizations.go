package handlers

import (
	"net/http"

	"presenti/internal/models"
	"presenti/internal/repo"
	"presenti/internal/services"

	"github.com/gin-gonic/gin"
)

type OrganizationHandler struct {
	orgService  *services.OrganizationService
	userService *services.UserService
}

func NewOrganizationHandler(
	orgService *services.OrganizationService,
	userService *services.UserService,
) *OrganizationHandler {
	return &OrganizationHandler{
		orgService:  orgService,
		userService: userService,
	}
}

type GeoInput struct {
	Latitude     float64 `json:"latitude" binding:"required"`
	Longitude    float64 `json:"longitude" binding:"required"`
	RadiusMeters int32   `json:"radius_meters"`
}

type BeaconInput struct {
	SSIDHint    string `json:"ssid_hint"`
	TargetBSSID string `json:"target_bssid"`
}

type CreateOrganizationRequest struct {
	Name             string          `json:"name" binding:"required,min=2,max=120"`
	Branch           string          `json:"branch" binding:"omitempty,max=120"`
	Code             string          `json:"code" binding:"required,min=4,max=20"`
	Country          string          `json:"country" binding:"required,min=2,max=56"`
	Region           *string         `json:"region" binding:"omitempty,max=120"`
	City             *string         `json:"city" binding:"omitempty,max=120"`
	Timezone         string          `json:"timezone" binding:"omitempty,max=64"`
	Phone            string          `json:"phone" binding:"omitempty,max=30"`
	VerificationMode string          `json:"verification_mode" binding:"omitempty,oneof=HYBRID GEOFENCE_ONLY"`
	Geo              *GeoInput       `json:"geo"`
	Beacon           *BeaconInput    `json:"beacon"`
	Departments      []string        `json:"departments"`
	Schedule         models.Schedule `json:"schedule" binding:"required"`
}

// CreateOrganization godoc
//
// @Summary      Create an organization
// @Description  Creates an organization and registers the caller as its field admin.
// @Tags         Organizations
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request body CreateOrganizationRequest true "Organization details"
// @Success      201 {object} models.OrganizationResponse "Organization created"
// @Failure      400 {object} map[string]string "Invalid request"
// @Failure      401 {object} map[string]string "Unauthorized"
// @Failure      403 {object} map[string]string "Account type cannot own an organization"
// @Failure      409 {object} map[string]string "Organization code already in use"
// @Failure      500 {object} map[string]string "Internal server error"
// @Router       /organizations [post]
func (h *OrganizationHandler) Create(c *gin.Context) {
	var req CreateOrganizationRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	actor, err := h.userService.GetUser(c.Request.Context(), userID(c))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	input := services.CreateOrganizationInput{
		Name:             req.Name,
		Branch:           req.Branch,
		Code:             req.Code,
		Country:          req.Country,
		Region:           req.Region,
		City:             req.City,
		Timezone:         req.Timezone,
		Phone:            req.Phone,
		VerificationMode: req.VerificationMode,
		Departments:      req.Departments,
		Schedule:         req.Schedule,
	}

	if req.Geo != nil {
		input.Latitude = req.Geo.Latitude
		input.Longitude = req.Geo.Longitude
		input.RadiusMeters = req.Geo.RadiusMeters
	}

	if req.Beacon != nil {
		input.SSIDHint = req.Beacon.SSIDHint
		input.TargetBSSID = req.Beacon.TargetBSSID
	}

	org, departments, err := h.orgService.Create(c.Request.Context(), actor, input)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusCreated, org.ToResponse(departments))
}

// LookupOrganization godoc
//
// @Summary      Look up an organization by code
// @Description  Confirms the organization a worker is about to join.
// @Tags         Organizations
// @Produce      json
// @Security     BearerAuth
// @Param        code path string true "Organization join code"
// @Success      200 {object} models.OrganizationResponse "Organization"
// @Failure      400 {object} map[string]string "Invalid request"
// @Failure      404 {object} map[string]string "Organization not found"
// @Router       /organization-codes/{code} [get]
func (h *OrganizationHandler) Lookup(c *gin.Context) {
	code := c.Param("code")
	if code == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "code is required"})
		return
	}

	org, departments, err := h.orgService.LookupByCode(c.Request.Context(), code)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, org.ToResponse(departments))
}

// GetMyOrganization godoc
//
// @Summary      Get my organization
// @Description  Returns the organization the authenticated account belongs to.
// @Tags         Organizations
// @Produce      json
// @Security     BearerAuth
// @Success      200 {object} models.OrganizationResponse "Organization"
// @Failure      401 {object} map[string]string "Unauthorized"
// @Failure      404 {object} map[string]string "The account has not joined an organization"
// @Router       /organizations/me [get]
func (h *OrganizationHandler) Me(c *gin.Context) {
	org, departments, err := h.orgService.GetForUser(c.Request.Context(), userID(c))
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, org.ToResponse(departments))
}

// GetOrganization godoc
//
// @Summary      Get an organization
// @Description  Returns an organization the caller belongs to.
// @Tags         Organizations
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "Organization ID"
// @Success      200 {object} models.OrganizationResponse "Organization"
// @Failure      401 {object} map[string]string "Unauthorized"
// @Failure      403 {object} map[string]string "Not a member"
// @Failure      404 {object} map[string]string "Organization not found"
// @Router       /organizations/{id} [get]
func (h *OrganizationHandler) Get(c *gin.Context) {
	org, departments, err := h.orgService.GetByID(
		c.Request.Context(),
		c.Param("id"),
		userID(c),
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, org.ToResponse(departments))
}

type UpdateAnchorsRequest struct {
	VerificationMode string       `json:"verification_mode" binding:"required,oneof=HYBRID GEOFENCE_ONLY"`
	Geo              *GeoInput    `json:"geo"`
	Beacon           *BeaconInput `json:"beacon"`
	IsCalibrated     *bool        `json:"is_calibrated"`
}

// UpdateAnchors godoc
//
// @Summary      Update verification anchors
// @Description  Sets the GPS geofence and/or office router BSSID for an organization (admin only).
// @Tags         Organizations
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "Organization ID"
// @Param        request body UpdateAnchorsRequest true "Anchor configuration"
// @Success      200 {object} models.OrganizationResponse "Updated organization"
// @Failure      400 {object} map[string]string "Invalid request"
// @Failure      403 {object} map[string]string "Not an organization admin"
// @Router       /organizations/{id}/anchors [patch]
func (h *OrganizationHandler) UpdateAnchors(c *gin.Context) {
	var req UpdateAnchorsRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	update := repo.OrganizationAnchorUpdate{
		VerificationMode: req.VerificationMode,
	}

	if req.Geo != nil {
		update.Latitude = req.Geo.Latitude
		update.Longitude = req.Geo.Longitude
		update.RadiusMeters = req.Geo.RadiusMeters
	}

	if req.Beacon != nil {
		update.SSIDHint = req.Beacon.SSIDHint
		update.TargetBSSID = req.Beacon.TargetBSSID
	}

	if req.IsCalibrated != nil {
		update.IsCalibrated = *req.IsCalibrated
	} else {
		update.IsCalibrated = update.RadiusMeters > 0
	}

	org, err := h.orgService.UpdateAnchors(
		c.Request.Context(),
		c.Param("id"),
		userID(c),
		update,
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	departments, err := h.orgService.Departments(c.Request.Context(), org.ID.String())
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, org.ToResponse(departments))
}

type UpdateOrganizationRequest struct {
	Name                         string          `json:"name" binding:"required,min=2,max=120"`
	Branch                       string          `json:"branch" binding:"omitempty,max=120"`
	Code                         string          `json:"code" binding:"omitempty,min=4,max=20"`
	Country                      string          `json:"country" binding:"required,min=2,max=56"`
	Region                       *string         `json:"region" binding:"omitempty,max=120"`
	City                         *string         `json:"city" binding:"omitempty,max=120"`
	Timezone                     string          `json:"timezone" binding:"required,max=64"`
	Phone                        string          `json:"phone" binding:"omitempty,max=30"`
	Schedule                     models.Schedule `json:"schedule" binding:"required"`
	FaceVerificationRequired     *bool           `json:"face_verification_required"`
	AllowDeviceBiometricFallback *bool           `json:"allow_device_biometric_fallback"`
}

// UpdateOrganization godoc
//
// @Summary      Update organization settings
// @Description  Replaces the organization's identity, location, contact and arrival policy. Full replace: omitted optional fields are cleared. Anchors and departments have their own endpoints.
// @Tags         Organizations
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "Organization ID"
// @Param        request body UpdateOrganizationRequest true "Organization settings"
// @Success      200 {object} models.OrganizationResponse "Updated organization"
// @Failure      400 {object} map[string]string "Invalid request or schedule"
// @Failure      403 {object} map[string]string "Not an organization admin"
// @Failure      409 {object} map[string]string "Organization code already in use"
// @Router       /organizations/{id} [patch]
func (h *OrganizationHandler) Update(c *gin.Context) {
	var req UpdateOrganizationRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	org, err := h.orgService.UpdateSettings(
		c.Request.Context(),
		c.Param("id"),
		userID(c),
		services.UpdateOrganizationSettingsInput{
			Name:                         req.Name,
			Branch:                       req.Branch,
			Code:                         req.Code,
			Country:                      req.Country,
			Region:                       req.Region,
			City:                         req.City,
			Timezone:                     req.Timezone,
			Phone:                        req.Phone,
			Schedule:                     req.Schedule,
			FaceVerificationRequired:     req.FaceVerificationRequired,
			AllowDeviceBiometricFallback: req.AllowDeviceBiometricFallback,
		},
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	departments, err := h.orgService.Departments(c.Request.Context(), org.ID.String())
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, org.ToResponse(departments))
}

type AddDepartmentRequest struct {
	Name string `json:"name" binding:"required,min=1,max=80"`
}

// AddDepartment godoc
//
// @Summary      Add a department
// @Description  Adds a department to an organization (admin only).
// @Tags         Organizations
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "Organization ID"
// @Param        request body AddDepartmentRequest true "Department name"
// @Success      201 {object} models.OrganizationResponse "Updated organization"
// @Failure      400 {object} map[string]string "Invalid request"
// @Failure      403 {object} map[string]string "Not an organization admin"
// @Router       /organizations/{id}/departments [post]
func (h *OrganizationHandler) AddDepartment(c *gin.Context) {
	var req AddDepartmentRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	org, departments, err := h.orgService.AddDepartment(
		c.Request.Context(),
		c.Param("id"),
		userID(c),
		req.Name,
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusCreated, org.ToResponse(departments))
}
