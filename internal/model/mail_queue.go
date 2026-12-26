package model

// MailQueueItem is one outgoing transactional email tracked for retries.
type MailQueueItem struct {
	ID            string `json:"id"`
	To            string `json:"to"`
	Subject       string `json:"subject"`
	Text          string `json:"text,omitempty"`
	HTML          string `json:"html,omitempty"`
	Kind          string `json:"kind"`
	Status        string `json:"status"` // queued | sent | failed
	Attempts      int    `json:"attempts"`
	LastError     string `json:"last_error,omitempty"`
	NextAttemptAt string `json:"next_attempt_at,omitempty"`
	CreatedAt     string `json:"created_at"`
	SentAt        string `json:"sent_at,omitempty"`
}
