package cmd

import (
	"testing"

	"github.com/derethil/carbon/internal/workforce"
)

func TestMatchesPreviousCostpointCustomerWithHiddenColumn(t *testing.T) {
	entry := workforce.TimeEntry{CustomerColumnHidden: true}
	if matched, err := matchesPreviousCostpointCustomer("Project A", entry); matched || err == nil {
		t.Fatalf("mapped project with hidden column matched %t with error %v; want an error", matched, err)
	}
	if matched, err := matchesPreviousCostpointCustomer("", entry); matched || err != nil {
		t.Fatalf("disabled sync with hidden column matched %t with error %v; want an unmatched entry", matched, err)
	}
}
