package parcel

type ParcelStore interface {
	Save(string, Parcel)
}

type ParcelMap map[string]Parcel

func (m ParcelMap) Save(id string, item Parcel) { m[id] = item }

func Accept(s ParcelStore, req AcceptRequest) AcceptResponse {
	item := Parcel{State: Arrived}
	s.Save(req.ID, item)
	return AcceptResponse{State: item.State}
}
