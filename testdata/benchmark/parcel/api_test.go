package parcel

import "testing"

type fakeStore struct{ item Parcel }

func (f *fakeStore) Save(_ string, item Parcel) { f.item = item }

func TestAccept(t *testing.T) {
	s := new(fakeStore)
	result := Accept(s, AcceptRequest{ID: "one"})
	if result.State != Arrived || s.item.State != Arrived {
		t.Fatal(result)
	}
}
