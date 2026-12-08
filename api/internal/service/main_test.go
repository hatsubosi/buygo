package service

import (
	"os"
	"testing"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/s3test"
)

func TestMain(m *testing.M) { os.Exit(s3test.Wrap(func() int { return pgtest.Run(m) })) }
