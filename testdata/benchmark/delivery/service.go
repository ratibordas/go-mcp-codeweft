package delivery

type DeliveryStore interface {
	Save(string, Delivery)
}

type DeliveryMap map[string]Delivery

func (m DeliveryMap) Save(id string, item Delivery) { m[id] = item }

func Confirm(s DeliveryStore, req ConfirmRequest) ConfirmResponse {
	item := Delivery{State: Delivered}
	s.Save(req.ID, item)
	return ConfirmResponse{State: item.State}
}
