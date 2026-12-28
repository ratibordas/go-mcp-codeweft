package library

import "testing"

type fakeStore struct{ item Loan }

func (f *fakeStore) Save(_ string, item Loan) { f.item = item }

func TestRenew(t *testing.T) {
	s := new(fakeStore)
	result := Renew(s, RenewRequest{ID: "one"})
	if result.State != Renewed || s.item.State != Renewed {
		t.Fatal(result)
	}
}
