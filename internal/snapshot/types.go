package snapshot

import "time"

// Row is the frozen, pseudonymized record exposed to consumers of a snapshot.
type Row struct {
	PostID       int64      `json:"post_id"`
	Channel      string     `json:"channel"`
	Language     string     `json:"language"`
	AuthorHash   string     `json:"author_hash"`
	Text         string     `json:"text"`
	PublicURL    string     `json:"url_public"`
	Sentiment    string     `json:"sentiment"`
	ModelVersion string     `json:"model_version"`
	CreatedAt    *time.Time `json:"created_at"`
	Withdrawn    bool       `json:"withdrawn"`
}

type Manifest struct {
	ValidationVersion int      `json:"validation_version,omitempty"`
	ValidationAlpha   *float64 `json:"validation_alpha,omitempty"`
	ValidationF1      *float64 `json:"validation_f1,omitempty"`
	Gate              string   `json:"gerbang"`
	ID                int64    `json:"id"`
	SurveyID          int64    `json:"survey_id"`
	Count             int      `json:"post_count"`
	SHA256            string   `json:"sha256"`
	Codebook          string   `json:"codebook"`
}
