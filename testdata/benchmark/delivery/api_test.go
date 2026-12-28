package delivery

import "testing"

type fakeStore struct{ item Delivery }

func (f *fakeStore) Save(_ string, item Delivery) { f.item = item }

func TestConfirm(t *testing.T) {
	s := new(fakeStore)
	result := Confirm(s, ConfirmRequest{ID: "one"})
	if result.State != Delivered || s.item.State != Delivered {
		t.Fatal(result)
	}
}
