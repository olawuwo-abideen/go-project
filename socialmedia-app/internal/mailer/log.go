package mailer

import "log"

// LogClient prints emails in the terminal instead of sending them.
// Only use it in development, because the links contain secret tokens.
type LogClient struct{}

func (LogClient) Send(templateFile, username, email string, data any, isSandbox bool) (int, error) {
	log.Printf("EMAIL (not sent) to=%s template=%s data=%+v", email, templateFile, data)
	return 200, nil
}
