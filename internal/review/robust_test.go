package review_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/devenjarvis/docket/internal/demo"
	"github.com/devenjarvis/docket/internal/model"
	"github.com/devenjarvis/docket/internal/repo"
	"github.com/devenjarvis/docket/internal/review"
)

// The page reads a review (Get, Compose) while its time tick and answers
// write to it. Run with -race: the copies handed out must share no map.
func TestAReviewIsReadWhileItChanges(t *testing.T) {
	eng, _ := start(t)
	const key = "acme/payments-api#4127"
	waitReady(t, eng, key)
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			_ = eng.SetAnswer(key, "d1", model.Answer{Option: "accept", Comment: "x"})
			eng.SetNotes(key, []model.Note{{ID: "n1", Body: "x"}})
		}
	}()
	for range 200 {
		v, ok := eng.Get(key)
		if !ok {
			t.Fatal("review went away")
		}
		for range v.Answers {
		}
		for range v.Notes {
		}
		_, _ = eng.Compose(key)
	}
	close(stop)
	wg.Wait()
}

// slowFirst blocks the first checkout until its context ends, the way a
// clone of a large repository would when a push arrives meanwhile.
type slowFirst struct {
	repo.Preparer
	calls   atomic.Int32
	blocked chan struct{}
}

func (s *slowFirst) Prepare(ctx context.Context, pr model.PR) (repo.Workspace, string, error) {
	if s.calls.Add(1) == 1 {
		close(s.blocked)
		<-ctx.Done()
		return repo.Workspace{}, "", ctx.Err()
	}
	return s.Preparer.Prepare(ctx, pr)
}

// A read cancelled during checkout because the pull request is to be read
// again must not be marked failed: the second read has to happen.
func TestARereadDuringCheckoutIsNotLostAsAFailure(t *testing.T) {
	slow := &slowFirst{blocked: make(chan struct{})}
	eng, _ := start(t, func(e *review.Engine, home string) {
		slow.Preparer = demo.Checkout{Home: home}
		e.Prep = slow
	})
	const key = "acme/payments-api#4127"
	select {
	case <-slow.blocked:
	case <-time.After(20 * time.Second):
		t.Fatal("the first read never began its checkout")
	}
	if err := eng.Reread(key); err != nil {
		t.Fatal(err)
	}
	waitReady(t, eng, key)
}
