package delivery

import "net/http"

func ConfirmHandler(s DeliveryStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		result := Confirm(s, ConfirmRequest{ID: r.PathValue("id")})
		_, _ = w.Write([]byte(result.State))
	}
}

func Register(mux *http.ServeMux, s DeliveryStore) {
	mux.HandleFunc("POST /deliveries/{id}/confirm", ConfirmHandler(s))
}

func NewAPI() http.Handler {
	mux := http.NewServeMux()
	Register(mux, DeliveryMap{})
	return mux
}
