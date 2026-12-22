package wiki_test

import (
	"testing"
	"time"
)

func TestKeepAnswerSameTime(t *testing.T) {
	w := testWiki(t)
	now := time.Now()
	for _, q := range []string{"first", "second"} {
		if _, err := w.KeepAnswer(q, "answer to "+q, now); err != nil {
			t.Fatal(err)
		}
	}
	answers, err := w.Answers()
	if err != nil {
		t.Fatal(err)
	}
	if len(answers) != 2 || answers[0].Question != "second" || answers[1].Question != "first" {
		t.Fatalf("want both answers, newest first, got %+v", answers)
	}
}
