package mailer

import "embed"

const (
	FromName              = "SocialMedia"
	maxRetires            = 3
	UserWelcomeTemplate   = "user_invitation.tmpl"
	PasswordResetTemplate = "password_reset.tmpl"
	DeleteAccountTemplate = "delete_account.tmpl"
)

//go:embed "templates"
var FS embed.FS

type Client interface {
	Send(templateFile, username, email string, data any, isSandbox bool) (int, error)
}
