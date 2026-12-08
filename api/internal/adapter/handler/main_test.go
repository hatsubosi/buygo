package handler

import (
	"testing"

	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

// testImages is the public image address the handler tests serve from.
const testImages = image.PublicBase("https://img.test")
