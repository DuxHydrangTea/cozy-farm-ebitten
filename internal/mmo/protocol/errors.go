package protocol

import "errors"

type ErrorCode string

const (
	CodeUnauthenticated      ErrorCode = "UNAUTHENTICATED"
	CodeForbidden            ErrorCode = "FORBIDDEN"
	CodeStaleRevision        ErrorCode = "STALE_REVISION"
	CodeRequestConflict      ErrorCode = "REQUEST_CONFLICT"
	CodeInvalidAction        ErrorCode = "INVALID_ACTION"
	CodeBagFull              ErrorCode = "BAG_FULL"
	CodeChannelFull          ErrorCode = "CHANNEL_FULL"
	CodeInvalidRequest       ErrorCode = "INVALID_REQUEST"
	CodeInvalidJSON          ErrorCode = "INVALID_JSON"
	CodeRequestTooLarge      ErrorCode = "REQUEST_TOO_LARGE"
	CodeInvalidCredentials   ErrorCode = "INVALID_CREDENTIALS"
	CodeUsernameTaken        ErrorCode = "USERNAME_TAKEN"
	CodeNotFound             ErrorCode = "NOT_FOUND"
	CodeRateLimited          ErrorCode = "RATE_LIMITED"
	CodeUnavailable          ErrorCode = "UNAVAILABLE"
	CodeInternal             ErrorCode = "INTERNAL"
	CodeActionBusy           ErrorCode = "ACTION_BUSY"
	CodeActionCooldown       ErrorCode = "ACTION_COOLDOWN"
	CodeActionLeaseExhausted ErrorCode = "ACTION_LEASE_EXHAUSTED"
	CodeCadenceRequired      ErrorCode = "CADENCE_REQUIRED"
)

// ErrorBody is both the JSON error object and an error that can be returned by
// the decoder. Messages below are intentionally generic: no sensitive body,
// token, invalid field value or internal errors are reflected to clients.
type ErrorBody struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}

func (e *ErrorBody) Error() string { return string(e.Code) + ": " + e.Message }

type ErrorResponse struct {
	Error ErrorBody `json:"error"`
}

func ErrorFor(code ErrorCode) *ErrorBody {
	message := "Internal server error."
	switch code {
	case CodeUnauthenticated:
		message = "Authentication required."
	case CodeForbidden:
		message = "The action is not permitted."
	case CodeStaleRevision:
		message = "Farm revision is stale."
	case CodeRequestConflict:
		message = "Request ID conflicts with an earlier command."
	case CodeInvalidAction:
		message = "Action or payload is invalid."
	case CodeBagFull:
		message = "Not enough bag space."
	case CodeChannelFull:
		message = "Town channel is full."
	case CodeInvalidRequest:
		message = "Request fields are invalid."
	case CodeInvalidJSON:
		message = "Expected a valid JSON object with known, unique fields."
	case CodeRequestTooLarge:
		message = "Request exceeds the size limit."
	case CodeInvalidCredentials:
		message = "Invalid credentials."
	case CodeUsernameTaken:
		message = "Username is unavailable."
	case CodeNotFound:
		message = "Resource not found."
	case CodeRateLimited:
		message = "Too many requests."
	case CodeUnavailable:
		message = "Service is temporarily unavailable."
	case CodeActionBusy:
		message = "Another tool action is pending."
	case CodeActionCooldown:
		message = "Tool action is cooling down."
	case CodeActionLeaseExhausted:
		message = "Reconnect before starting another tool action."
	case CodeCadenceRequired:
		message = "Tool action requires server cadence."
	case CodeInternal:
	default:
		code = CodeInternal
	}
	return &ErrorBody{Code: code, Message: message}
}

func ErrorCodeOf(err error) ErrorCode {
	var e *ErrorBody
	if errors.As(err, &e) && e != nil {
		return e.Code
	}
	return CodeInternal
}

func ErrorEnvelope(code ErrorCode) ErrorResponse { return ErrorResponse{Error: *ErrorFor(code)} }
