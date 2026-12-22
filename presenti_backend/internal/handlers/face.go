package handlers

import (
	"io"
	"net/http"
	"strings"
	"time"

	"presenti/internal/models"
	"presenti/internal/services"

	"github.com/gin-gonic/gin"
)

type FaceHandler struct {
	faceService *services.FaceService
}

func NewFaceHandler(faceService *services.FaceService) *FaceHandler {
	return &FaceHandler{faceService: faceService}
}

type FaceChallengeRequest struct {
	Purpose string `json:"purpose" binding:"omitempty,oneof=verify enroll"`
}

// CreateChallenge godoc
//
// @Summary      Create a face challenge
// @Description  Issues a short-lived (5 minute), single-use, user-bound ordered action challenge. purpose=verify (default) returns 2 actions for clock-in verification; purpose=enroll returns all 4 actions for face enrollment. look_straight is the implicit alignment precondition, never issued.
// @Tags         Face
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request body FaceChallengeRequest false "Challenge purpose: verify (default) or enroll"
// @Success      201 {object} map[string]interface{} "Challenge: challenge_id, ordered actions (2 for verify, 4 for enroll), expires_in seconds"
// @Failure      400 {object} map[string]string "Invalid request or purpose"
// @Failure      401 {object} map[string]string "Unauthorized"
// @Router       /face/challenge [post]
func (h *FaceHandler) CreateChallenge(c *gin.Context) {
	var req FaceChallengeRequest
	_ = c.ShouldBindJSON(&req)

	challenge, err := h.faceService.CreateChallenge(
		c.Request.Context(),
		userID(c),
		req.Purpose,
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"challenge_id": challenge.ID,
		"actions":      challenge.Actions,
		"expires_in":   int(h.faceService.ChallengeTTL().Seconds()),
	})
}

// Enroll godoc
//
// @Summary      Start a face enrollment job
// @Description  Consumes a purpose=enroll challenge (4 ordered actions) and a video showing straight -> each prompted action, stores the evidence and enqueues asynchronous analysis. Poll GET /face/jobs/{id} for the outcome (status verified + enrolled=true, or rejected with reason).
// @Tags         Face
// @Accept       multipart/form-data
// @Produce      json
// @Security     BearerAuth
// @Param        challenge_id formData string true "Enroll challenge ID from POST /face/challenge with purpose=enroll"
// @Param        video formData file true "Video (max 10s) of the straight preamble followed by the 4 prompted actions"
// @Success      202 {object} map[string]interface{} "Job accepted: job_id, status=pending"
// @Failure      400 {object} map[string]string "Invalid evidence or challenge"
// @Failure      409 {object} map[string]string "Challenge already used"
// @Failure      413 {object} map[string]string "Evidence too large"
// @Failure      503 {object} map[string]string "Face service unavailable"
// @Router       /face/enroll [post]
func (h *FaceHandler) Enroll(c *gin.Context) {
	challengeID := strings.TrimSpace(c.PostForm("challenge_id"))
	if challengeID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "challenge_id is required"})
		return
	}

	filename, video, err := readFaceVideo(c)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	job, err := h.faceService.PrepareEnroll(
		c.Request.Context(),
		userID(c),
		challengeID,
		filename,
		video,
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusAccepted, gin.H{
		"job_id": job.ID,
		"status": job.Status,
	})
}

// Verify godoc
//
// @Summary      Start a face verification job
// @Description  Consumes a purpose=verify challenge and uploaded video, stores the evidence and enqueues asynchronous analysis. Poll GET /face/jobs/{id}: when status=verified the response carries a short-lived single-use verification_id for attendance clock-in.
// @Tags         Face
// @Accept       multipart/form-data
// @Produce      json
// @Security     BearerAuth
// @Param        challenge_id formData string true "Verify challenge ID from POST /face/challenge with purpose=verify"
// @Param        video formData file true "Video showing the straight preamble then the 2 prompted actions"
// @Success      202 {object} map[string]interface{} "Job accepted: job_id, status=pending"
// @Failure      400 {object} map[string]string "Invalid request or challenge"
// @Failure      409 {object} map[string]string "Challenge already used"
// @Router       /face/verify [post]
func (h *FaceHandler) Verify(c *gin.Context) {
	challengeID := strings.TrimSpace(c.PostForm("challenge_id"))
	if challengeID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "challenge_id is required"})
		return
	}

	filename, video, err := readFaceVideo(c)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	job, err := h.faceService.PrepareVerify(
		c.Request.Context(),
		userID(c),
		challengeID,
		filename,
		video,
	)
	if err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusAccepted, gin.H{
		"job_id": job.ID,
		"status": job.Status,
	})
}

// JobStatus godoc
//
// @Summary      Face job status
// @Description  Polls an enroll/verify job. status=verified carries verification_id (verify, for clock-in) or enrolled=true (enroll); status=rejected has a reason; status=failed means inference failed after retries.
// @Tags         Face
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "Job ID returned by /face/enroll or /face/verify"
// @Success      200 {object} map[string]interface{} "Job status"
// @Failure      401 {object} map[string]string "Unauthorized"
// @Failure      404 {object} map[string]string "Job not found"
// @Router       /face/jobs/{id} [get]
func (h *FaceHandler) JobStatus(c *gin.Context) {
	job, err := h.faceService.GetJob(c.Request.Context(), userID(c), c.Param("id"))
	if err != nil {
		writeServiceError(c, err)
		return
	}

	response := gin.H{
		"id":       job.ID,
		"purpose":  job.Purpose,
		"status":   job.Status,
		"verified": job.Verified,
		"reason":   job.Reason,
	}

	if job.Status == models.FaceStatusVerified {
		if job.Purpose == models.FacePurposeVerify {
			response["verification_id"] = job.ID
			if job.ExpiresAt != nil {
				response["expires_in"] = int(time.Until(*job.ExpiresAt).Seconds())
			}
		}
		if job.Purpose == models.FacePurposeEnroll {
			response["enrolled"] = true
		}
	}

	c.JSON(http.StatusOK, response)
}

// Status godoc
//
// @Summary      Face enrollment status
// @Description  Reports whether the authenticated account has an enrolled face template.
// @Tags         Face
// @Produce      json
// @Security     BearerAuth
// @Success      200 {object} map[string]interface{} "Status"
// @Router       /face/status [get]
func (h *FaceHandler) Status(c *gin.Context) {
	enrolled, enrollment, err := h.faceService.Status(c.Request.Context(), userID(c))
	if err != nil {
		writeServiceError(c, err)
		return
	}

	response := gin.H{"enrolled": enrolled}
	if enrollment != nil {
		response["enrolled_at"] = enrollment.UpdatedAt
		response["model_version"] = enrollment.ModelVersion
	}

	c.JSON(http.StatusOK, response)
}

// DeleteEnrollment godoc
//
// @Summary      Delete face enrollment
// @Description  Removes the authenticated account's biometric template and cached enrollment flag.
// @Tags         Face
// @Produce      json
// @Security     BearerAuth
// @Success      200 {object} map[string]interface{} "Deleted"
// @Router       /face/enrollment [delete]
func (h *FaceHandler) DeleteEnrollment(c *gin.Context) {
	if err := h.faceService.DeleteEnrollment(c.Request.Context(), userID(c)); err != nil {
		writeServiceError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true})
}

func readFaceVideo(c *gin.Context) (string, []byte, error) {
	header, err := c.FormFile("video")
	if err != nil {
		header, err = c.FormFile("file")
	}
	if err != nil || header == nil {
		return "", nil, services.ErrFaceInvalidEvidence
	}
	if header.Size <= 0 {
		return "", nil, services.ErrFaceInvalidEvidence
	}

	file, err := header.Open()
	if err != nil {
		return "", nil, services.ErrFaceInvalidEvidence
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		return "", nil, services.ErrFaceInvalidEvidence
	}

	return header.Filename, data, nil
}
