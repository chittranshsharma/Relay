package relay

import "time"

const InboxPageSize = 25

type Delivery struct {
	LeadID   string    `json:"lead_id"`
	State    string    `json:"state"`
	Attempts int       `json:"attempts"`
	Created  time.Time `json:"created"`
}

type Inbox struct {
	Ready     int        `json:"ready"`
	Uncertain int        `json:"uncertain"`
	Review    int        `json:"review"`
	Done      int        `json:"done"`
	Items     []Delivery `json:"items"`
	PageSize  int        `json:"page_size"`
}
