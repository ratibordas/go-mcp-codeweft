package parcel

import "net/http"

func AcceptHandler(s ParcelStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		result := Accept(s, AcceptRequest{ID: r.PathValue("id")})
		_, _ = w.Write([]byte(result.State))
	}
}

func Register(mux *http.ServeMux, s ParcelStore) {
	mux.HandleFunc("POST /parcels/{id}/accept", AcceptHandler(s))
}

func NewAPI() http.Handler {
	mux := http.NewServeMux()
	Register(mux, ParcelMap{})
	return mux
}
