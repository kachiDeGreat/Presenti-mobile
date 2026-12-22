package services

import "errors"

var ErrEmailAlreadyExists = errors.New("email already exists")
var (
	ErrUserNotFound    = errors.New("user not found")
	ErrAlreadyVerified = errors.New("email already verified")
	ErrInvalidOTP      = errors.New("invalid or expired OTP")
	ErrSystemFault     = errors.New("Internal System Error Occured")
)

var (
	ErrInvalidCredentials     = errors.New("invalid email or password")
	ErrEmailNotVerified       = errors.New("email not verified")
	ErrAccountDisabled        = errors.New("account is disabled")
	ErrInvalidRefreshToken    = errors.New("invalid refresh token")
	ErrVerificationNotAllowed = errors.New("account verification not allowed")
	ErrTooManyAttempts        = errors.New("too many verification attempts; request a new code")
	ErrAccountLocked          = errors.New("too many failed login attempts; try again later")
	ErrResendCooldown         = errors.New("verification email was sent recently; try again shortly")
	ErrInvalidResetToken      = errors.New("invalid or expired password reset token")
)

var (
	ErrGoogleDisabled        = errors.New("google sign-in is not configured")
	ErrGoogleTokenInvalid    = errors.New("invalid google id token")
	ErrGoogleEmailUnverified = errors.New("google account email is not verified")
)

var (
	ErrInvalidRole           = errors.New("role must be workforce_member or field_admin")
	ErrOrganizationNotFound  = errors.New("organization not found")
	ErrOrganizationCodeTaken = errors.New("organization code is already in use")
	ErrNotOrganizationAdmin  = errors.New("you are not an admin of this organization")
	ErrAlreadyMember         = errors.New("you are already a member of this organization")
	ErrDepartmentUnknown     = errors.New("that department does not exist in this organization")
	ErrMembershipNotFound    = errors.New("member not found")
	ErrMembershipInactive    = errors.New("membership is not active")
	ErrWindowClosed          = errors.New("the attendance window is closed")
	ErrAlreadyPunchedToday   = errors.New("you have already clocked in today")
	ErrNotPunchedToday       = errors.New("you have not clocked in today")
	ErrAlreadySignedOut      = errors.New("you have already signed out today")
	ErrSignOutNotOpen        = errors.New("sign-out is not open yet")
	ErrDeviceNotBound        = errors.New("this device is not bound to your account")
	ErrDeviceBoundToOther    = errors.New("this device is bound to another worker")
	ErrInvalidCoordinates    = errors.New("a valid latitude and longitude are required")
	ErrOutsideGeofence       = errors.New("you are outside the organization perimeter")
	ErrPresenceUnconfigured  = errors.New("the organization has no verification anchors configured")
)

var (
	ErrInvalidOrganizationCode   = errors.New("organization code must be 4-20 letters or digits")
	ErrInvalidVerificationMode   = errors.New("verification mode must be HYBRID or GEOFENCE_ONLY")
	ErrInvalidCountry            = errors.New("country must be a 2-letter ISO 3166-1 code")
	ErrInvalidTimezone           = errors.New("timezone must be a valid IANA name, e.g. Africa/Lagos")
	ErrInvalidRadius             = errors.New("radius must be between 0 and 10000 meters")
	ErrInvalidMembershipStatus   = errors.New("status must be ACTIVE, SUSPENDED or BLOCKED")
	ErrFacePhotoRequired         = errors.New("a face photo is required")
	ErrAlreadyInOrganization     = errors.New("your account already belongs to an organization")
	ErrInvalidMemberName         = errors.New("full name cannot be empty")
	ErrUnknownShift              = errors.New("that shift does not exist in this organization")
	ErrShiftAssignmentNotAllowed = errors.New("this organization does not use shifts")
	ErrFacePhotoTooLarge         = errors.New("face photo must be smaller than 950000 bytes")
)

// Server-side face verification errors.
var (
	ErrFaceNotEnrolled          = errors.New("no face enrollment found for this account")
	ErrFaceChallengeInvalid     = errors.New("invalid face verification challenge")
	ErrFaceChallengeExpired     = errors.New("face verification challenge has expired; request a new one")
	ErrFaceChallengeConsumed    = errors.New("face verification challenge has already been used")
	ErrFaceVerificationInvalid  = errors.New("face verification is invalid or expired; scan again")
	ErrFaceVerificationRequired = errors.New("face verification is required for clock-in")
	ErrFaceInferenceFailed      = errors.New("face verification service is unavailable; try again")
	ErrFaceInvalidEvidence      = errors.New("a video evidence file is required")
	ErrFaceEvidenceTooLarge     = errors.New("video evidence exceeds the allowed size")
	ErrFaceInvalidPurpose       = errors.New("challenge purpose must be verify or enroll")
	ErrFaceJobNotFound          = errors.New("face job not found")
)

// FaceRejectedError describes a completed verify/enroll attempt that the server
// rejected (liveness, mismatch, no face, low quality, failed challenge actions).
type FaceRejectedError struct {
	Reason  string
	Message string
}

func (e *FaceRejectedError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return e.Reason
}

// WindowError carries the human readable reason a punch was refused so the
// handler can surface it without leaking internals.
type WindowError struct {
	Reason string
}

func (e *WindowError) Error() string {
	if e.Reason == "" {
		return ErrWindowClosed.Error()
	}

	return e.Reason
}

func (e *WindowError) Unwrap() error {
	return ErrWindowClosed
}
