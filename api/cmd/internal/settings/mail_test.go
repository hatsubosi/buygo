package settings

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Mail is all of the five settings or none of them, and no value of a secret
// is printed.
func TestRule_NT08_MailSettingsAreAllOrNone(t *testing.T) {
	full := map[string]string{
		"BUYGO_SMTP_HOST": "smtp.example.com", "BUYGO_SMTP_PORT": "587", "BUYGO_SMTP_USERNAME": "name-secret",
		"BUYGO_SMTP_PASSWORD": "word-secret", "BUYGO_MAIL_FROM": "BuyGo <no-reply@example.com>",
	}
	s, errs := Load(getter(goodProduction(), nil))
	require.Empty(t, errs)
	assert.Nil(t, s.Mail)
	assert.Contains(t, s.Summary(), "mail: off")

	s, errs = Load(getter(goodProduction(), full))
	require.Empty(t, errs)
	require.NotNil(t, s.Mail)
	assert.False(t, s.Mail.Development)
	assert.Contains(t, s.Summary(), "mail: on, no daily limit")
	assert.NotContains(t, strings.Join(s.Summary(), "\n"), "secret")

	withLimit := map[string]string{"BUYGO_MAIL_DAILY_LIMIT": "100"}
	for k, v := range full {
		withLimit[k] = v
	}
	s, errs = Load(getter(goodProduction(), withLimit))
	require.Empty(t, errs)
	assert.Equal(t, 100, s.MailDailyLimit)
	assert.Contains(t, s.Summary(), "mail: on, at most 100 letters in 24 hours")

	for name := range full {
		for _, part := range []map[string]string{{name: full[name]}, without(full, name)} {
			_, errs := Load(getter(goodProduction(), part))
			require.NotEmpty(t, errs, "%v", part)
			for _, err := range errs {
				assert.NotContains(t, err.Error(), "secret")
			}
		}
	}
	for name, bad := range map[string]string{
		"BUYGO_SMTP_PORT": "smtp", "BUYGO_SMTP_HOST": "smtp://mail.example.com", "BUYGO_MAIL_FROM": "nobody",
		"BUYGO_MAIL_DAILY_LIMIT": "-1",
	} {
		env := map[string]string{name: bad}
		for k, v := range full {
			if k != name {
				env[k] = v
			}
		}
		_, errs := Load(getter(goodProduction(), env))
		if assert.Len(t, errs, 1, name) {
			assert.Contains(t, errs[0].Error(), name)
		}
	}
}

func without(m map[string]string, name string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		if k != name {
			out[k] = v
		}
	}
	return out
}
