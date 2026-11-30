package lenovo

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUserAgentStartsLikeABrowserAndNamesFirmirror(t *testing.T) {
	assert.True(t, strings.HasPrefix(UserAgent, "Mozilla/5.0 ("))
	assert.Contains(t, UserAgent, "firmirror")
}
