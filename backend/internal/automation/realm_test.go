package automation

import (
	"testing"
	"time"
)

func TestPaymentTermsAndDueState(t *testing.T) {
	now := time.Now().Unix()
	valid := Spec{
		Recipient: "g1pjgrt39grq2qf7nflwr7eht5d7kwa64x66pctv", Amount: "10", Max: "20",
		Total: "100", Interval: "60", Expires: itoa(now + 20),
	}
	if err := valid.Validate(time.Unix(now, 0)); err != nil {
		t.Fatal(err)
	}
	over := valid
	over.Amount = "21"
	if over.Validate(time.Unix(now, 0)) == nil {
		t.Fatal("accepted amount over the per-execution cap")
	}
	policy, err := parsePolicy("1|owner|recipient|keeper|10|20|100|60|" + itoa(now+20) +
		"|" + itoa(now) + "|10|90|2|false|false")
	if err != nil || !policy.Due("keeper", now) || policy.Due("other", now) || policy.Due("keeper", now+20) {
		t.Fatalf("unexpected policy decision: %+v, %v", policy, err)
	}
	policy.Spent++
	if policy.Due("keeper", now) {
		t.Fatal("accepted payment over the lifetime cap")
	}
}
