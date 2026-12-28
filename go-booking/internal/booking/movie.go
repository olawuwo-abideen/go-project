package booking

import "fmt"

type Movie struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Rows        int    `json:"rows"`
	SeatsPerRow int    `json:"seats_per_row"`
}

var Movies = []Movie{
	{ID: "inception", Title: "Inception", Rows: 5, SeatsPerRow: 8},
	{ID: "dune", Title: "Dune: Part Two", Rows: 4, SeatsPerRow: 6},
}

// SeatExists goes through every real seat (A1, A2, B1...) looking for a match
func SeatExists(movieID, seatID string) bool {
	for _, m := range Movies {
		if m.ID != movieID {
			continue
		}
		for row := range m.Rows {
			for num := 1; num <= m.SeatsPerRow; num++ {
				if fmt.Sprintf("%c%d", 'A'+row, num) == seatID {
					return true
				}
			}
		}
	}
	return false
}
