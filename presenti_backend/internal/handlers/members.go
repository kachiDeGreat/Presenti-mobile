package handlers

import (
	"net/http"

	"presenti/internal/services"

	"github.com/gin-gonic/gin"
)

type MemberHandler struct {
	memberService *services.MemberService
	userService   *services.UserService
}

func NewMemberHandler(
	memberService *services.MemberService,
	userService *services.UserService,
) *MemberHandler {
	return &MemberHandler{
		memberService: memberService,
		userService:   userService,
	}
}

type JoinOrganizationRequest struct {
	OrgCode    string `json:"org_code" binding:"required,min=4,max=20"`
	Department string `json:"department" binding:"omitempty,max=80"`
}

// JoinOrganization godoc
//
// @Summary      Join an organization
// @Description  Adds the authenticated workforce member to an organization using its join code.
// @Tags         Members
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request body JoinOrganizationRequest true "Join details"
// @Success      201 {object} models.MemberResponse "Membership created"
// @Failure      400 {object} map[string]string "Invalid request"
// @Failure      404 {object} map[string]string "Organization or department not found"
// @Failure      409 {object} map[string]string "Already a member"
// @Router       /memberships/join [post]
func (h *MemberHandler) Join(c *gin.Context) {
	var req JoinOrganizationRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	actor, err := h.userService.GetUser(c.Request.Context(), userID(c))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	member, err := h.memberService.Join(
		c.Request.Context(),
		actor,
		req.OrgCode,
		req.Department,
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusCreated, member.ToResponse(false))
}

// ListMembers godoc
//
// @Summary      List organization members
// @Description  Returns the member directory for an organization (admin only).
// @Tags         Members
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "Organization ID"
// @Param        status query string false "Filter by ACTIVE, SUSPENDED or BLOCKED"
// @Success      200 {object} map[string]interface{} "Members"
// @Failure      401 {object} map[string]string "Unauthorized"
// @Failure      403 {object} map[string]string "Not an organization admin"
// @Router       /organizations/{id}/members [get]
func (h *MemberHandler) List(c *gin.Context) {
	members, err := h.memberService.List(
		c.Request.Context(),
		c.Param("id"),
		userID(c),
		c.Query("status"),
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	responses := make([]any, 0, len(members))
	for _, member := range members {
		responses = append(responses, member.ToResponse(false))
	}

	c.JSON(http.StatusOK, gin.H{
		"members": responses,
		"total":   len(responses),
	})
}

// GetMember godoc
//
// @Summary      Get a member
// @Description  Returns a member profile. Members may read their own record; admins may read any.
// @Tags         Members
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "Membership ID"
// @Success      200 {object} models.MemberResponse "Member"
// @Failure      401 {object} map[string]string "Unauthorized"
// @Failure      403 {object} map[string]string "Not allowed"
// @Failure      404 {object} map[string]string "Member not found"
// @Router       /members/{id} [get]
func (h *MemberHandler) Get(c *gin.Context) {
	member, err := h.memberService.Get(
		c.Request.Context(),
		c.Param("id"),
		userID(c),
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, member.ToResponse(true))
}

type UpdateMemberStatusRequest struct {
	Status     string  `json:"status" binding:"required,oneof=ACTIVE SUSPENDED BLOCKED"`
	FlagReason *string `json:"flag_reason" binding:"omitempty,max=500"`
}

// UpdateMemberStatus godoc
//
// @Summary      Update member status
// @Description  Suspends, blocks or reactivates a member (admin only).
// @Tags         Members
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "Membership ID"
// @Param        request body UpdateMemberStatusRequest true "New status"
// @Success      200 {object} models.MemberResponse "Updated member"
// @Failure      400 {object} map[string]string "Invalid request"
// @Failure      403 {object} map[string]string "Not an organization admin"
// @Router       /members/{id}/status [patch]
func (h *MemberHandler) UpdateStatus(c *gin.Context) {
	var req UpdateMemberStatusRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	member, err := h.memberService.UpdateStatus(
		c.Request.Context(),
		c.Param("id"),
		userID(c),
		req.Status,
		req.FlagReason,
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, member.ToResponse(false))
}

type EnrollFaceRequest struct {
	FacePhotoURL string `json:"face_photo_url" binding:"required"`
	// FaceEmbedding is optional; the client computes it on device.
	FaceEmbedding []byte `json:"face_embedding"`
}

// EnrollFace godoc
//
// @Summary      Enroll a member face
// @Description  Stores the reference face photo used for 1-to-1 attendance verification.
// @Tags         Members
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "Membership ID"
// @Param        request body EnrollFaceRequest true "Face reference"
// @Success      200 {object} models.MemberResponse "Updated member"
// @Failure      400 {object} map[string]string "Invalid request"
// @Failure      403 {object} map[string]string "Not allowed"
// @Router       /members/{id}/face [post]
func (h *MemberHandler) EnrollFace(c *gin.Context) {
	var req EnrollFaceRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	member, err := h.memberService.EnrollFace(
		c.Request.Context(),
		c.Param("id"),
		userID(c),
		req.FacePhotoURL,
		req.FaceEmbedding,
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, member.ToResponse(false))
}

// ClearFace godoc
//
// @Summary      Clear a member face
// @Description  Removes the enrolled reference face (admin only).
// @Tags         Members
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "Membership ID"
// @Success      200 {object} models.MemberResponse "Updated member"
// @Failure      403 {object} map[string]string "Not an organization admin"
// @Router       /members/{id}/face [delete]
func (h *MemberHandler) ClearFace(c *gin.Context) {
	member, err := h.memberService.ClearFace(
		c.Request.Context(),
		c.Param("id"),
		userID(c),
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, member.ToResponse(false))
}

// ResetMemberDevice godoc
//
// @Summary      Reset a member device binding
// @Description  Unbinds the hardware fingerprint so the worker can bind a new phone (admin only).
// @Tags         Members
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "Membership ID"
// @Success      200 {object} models.MemberResponse "Updated member"
// @Failure      403 {object} map[string]string "Not an organization admin"
// @Router       /members/{id}/reset-device [post]
func (h *MemberHandler) ResetDevice(c *gin.Context) {
	member, err := h.memberService.ResetDevice(
		c.Request.Context(),
		c.Param("id"),
		userID(c),
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, member.ToResponse(false))
}

// DeleteMember godoc
//
// @Summary      Remove a member
// @Description  Deletes a membership from the organization (admin only).
// @Tags         Members
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "Membership ID"
// @Success      204 "Member removed"
// @Failure      403 {object} map[string]string "Not an organization admin"
// @Router       /members/{id} [delete]
func (h *MemberHandler) Delete(c *gin.Context) {
	if err := h.memberService.Delete(
		c.Request.Context(),
		c.Param("id"),
		userID(c),
	); err != nil {
		writeServiceError(c, err)
		return
	}

	c.Status(http.StatusNoContent)
}

type UpdateMemberRequest struct {
	FullName   *string `json:"full_name" binding:"omitempty,min=2,max=120"`
	Phone      *string `json:"phone" binding:"omitempty,max=30"`
	Department *string `json:"department" binding:"omitempty,max=80"`
	// Send an empty string to clear the assigned shift.
	AssignedShiftID *string `json:"assigned_shift_id" binding:"omitempty,max=40"`
}

// UpdateMember godoc
//
// @Summary      Update a member
// @Description  Updates a member's name, phone, department or assigned shift (admin only).
// @Tags         Members
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "Membership ID"
// @Param        request body UpdateMemberRequest true "Fields to change"
// @Success      200 {object} models.MemberResponse "Updated member"
// @Failure      400 {object} map[string]string "Invalid request or unknown shift"
// @Failure      403 {object} map[string]string "Not an organization admin"
// @Failure      404 {object} map[string]string "Member or department not found"
// @Router       /members/{id} [patch]
func (h *MemberHandler) Update(c *gin.Context) {
	var req UpdateMemberRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	member, err := h.memberService.UpdateProfile(
		c.Request.Context(),
		c.Param("id"),
		userID(c),
		services.UpdateMemberInput{
			FullName:        req.FullName,
			Phone:           req.Phone,
			Department:      req.Department,
			AssignedShiftID: req.AssignedShiftID,
		},
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, member.ToResponse(false))
}
