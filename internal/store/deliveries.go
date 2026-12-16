package store

import (
	"database/sql"
	"encoding/json"
	"time"
)

// Delivery statuses. A delivery for a job with a gate waits as pending until a gate
// check claims it; the check moves it to gating, then to accepted or failed.
const (
	DeliveryPending   = "pending"
	DeliveryGating    = "gating"
	DeliveryAccepted  = "accepted"
	DeliveryKnown     = "known"
	DeliveryFiltered  = "filtered"
	DeliveryRejected  = "rejected"
	DeliveryQueueFull = "queue full"
	DeliveryFailed    = "failed"
	DeliveryDuplicate = "duplicate"
	DeliveryUnrouted  = "unrouted" // a verified delivery that no job takes
)

// Delivery is one webhook request or one cue fire for a job.
type Delivery struct {
	ID       int64           `json:"id"`
	Job      string          `json:"job"`
	At       int64           `json:"at"`
	Delivery string          `json:"delivery"` // the sender's delivery ID; empty when it sent none
	Event    string          `json:"event"`
	Source   string          `json:"source"` // webhook or fire
	Status   string          `json:"status"`
	Detail   string          `json:"detail"`
	Item     string          `json:"item,omitempty"`
	Code     int             `json:"code"` // the HTTP status that cue answered
	Body     json.RawMessage `json:"body,omitempty"`
	Repo     string          `json:"repo,omitempty"` // the repository of the forward entry, from the config
	// BodyHash is the hex SHA-256 of a signed body; empty for a cue fire and a token delivery.
	BodyHash string `json:"-"`
}

const deliverySchema = `
CREATE TABLE IF NOT EXISTS deliveries (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  job TEXT NOT NULL, at INTEGER NOT NULL,
  delivery TEXT NOT NULL DEFAULT '', event TEXT NOT NULL DEFAULT '', source TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL, detail TEXT NOT NULL DEFAULT '', item TEXT NOT NULL DEFAULT '',
  code INTEGER NOT NULL DEFAULT 0, body TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS deliveries_job ON deliveries(job, status);
CREATE INDEX IF NOT EXISTS deliveries_id ON deliveries(job, delivery);
`

const deliveryCols = `id,job,at,delivery,event,source,status,detail,item,code,body,repo`

func scanDelivery(row interface{ Scan(...any) error }) (Delivery, error) {
	var d Delivery
	var body string
	err := row.Scan(&d.ID, &d.Job, &d.At, &d.Delivery, &d.Event, &d.Source, &d.Status, &d.Detail, &d.Item, &d.Code, &body, &d.Repo)
	if body != "" {
		d.Body = json.RawMessage(body)
	}
	return d, err
}

// LogDelivery stores a delivery and returns its row ID.
func (s *Store) LogDelivery(d Delivery) (int64, error) {
	if d.At == 0 {
		d.At = now()
	}
	res, err := s.DB.Exec(`INSERT INTO deliveries(job,at,delivery,event,source,status,detail,item,code,body,repo,body_hash) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		d.Job, d.At, d.Delivery, Clean(d.Event), d.Source, d.Status, Clean(d.Detail), d.Item, d.Code, string(d.Body), d.Repo, d.BodyHash)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// DeliveryByID returns the first stored delivery of a job with a sender's delivery ID
// that cue took: one it answered with a 2xx code. A refused delivery (a bad signature,
// a full queue, a payload that fails its params) does not count, so the sender can
// deliver it again with the same ID, as GitHub's redelivery does.
func (s *Store) DeliveryByID(job, delivery string) (Delivery, bool) {
	if delivery == "" {
		return Delivery{}, false
	}
	d, err := scanDelivery(s.DB.QueryRow(`SELECT `+deliveryCols+` FROM deliveries WHERE job=? AND delivery=? AND code BETWEEN 200 AND 299 AND status<>? ORDER BY id LIMIT 1`,
		job, delivery, DeliveryDuplicate))
	return d, err == nil
}

// DeliveryByBody returns the first stored delivery of a job, at or after since, with a
// signed body of the hash bodyHash, that cue took: one it answered with a 2xx code.
func (s *Store) DeliveryByBody(job, bodyHash string, since time.Time) (Delivery, bool) {
	if bodyHash == "" {
		return Delivery{}, false
	}
	d, err := scanDelivery(s.DB.QueryRow(`SELECT `+deliveryCols+` FROM deliveries WHERE job=? AND body_hash=? AND at>=? AND code BETWEEN 200 AND 299 AND status<>? ORDER BY id LIMIT 1`,
		job, bodyHash, since.Unix(), DeliveryDuplicate))
	return d, err == nil
}

// Deliveries lists a job's deliveries, newest first, without their bodies.
func (s *Store) Deliveries(job string, limit int) ([]Delivery, error) {
	rows, err := s.DB.Query(`SELECT id,job,at,delivery,event,source,status,detail,item,code,'',repo FROM deliveries WHERE job=? ORDER BY id DESC LIMIT ?`, job, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Delivery
	for rows.Next() {
		d, err := scanDelivery(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// PendingDeliveries counts the deliveries of a job that wait for a gate check.
func (s *Store) PendingDeliveries(job string) int {
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM deliveries WHERE job=? AND status=?`, job, DeliveryPending).Scan(&n)
	return n
}

// PeekDeliveries returns the pending deliveries of a job, oldest first, and leaves
// them pending.
func (s *Store) PeekDeliveries(job string) ([]Delivery, error) {
	return s.deliveriesWith(s.DB, job, DeliveryPending)
}

// ClaimDeliveries moves the pending deliveries of a job to gating and returns them,
// oldest first. One gate check gets all deliveries that arrived since the last one.
func (s *Store) ClaimDeliveries(job string) ([]Delivery, error) {
	var out []Delivery
	err := s.Tx(func(tx *sql.Tx) error {
		var err error
		out, err = s.deliveriesWith(tx, job, DeliveryPending)
		if err != nil || len(out) == 0 {
			return err
		}
		_, err = tx.Exec(`UPDATE deliveries SET status=? WHERE job=? AND status=? AND id<=?`, DeliveryGating, job, DeliveryPending, out[len(out)-1].ID)
		return err
	})
	return out, err
}

func (s *Store) deliveriesWith(q interface {
	Query(string, ...any) (*sql.Rows, error)
}, job, status string) ([]Delivery, error) {
	rows, err := q.Query(`SELECT `+deliveryCols+` FROM deliveries WHERE job=? AND status=? ORDER BY id`, job, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Delivery
	for rows.Next() {
		d, err := scanDelivery(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// FinishDeliveries sets the status and detail of claimed deliveries.
func (s *Store) FinishDeliveries(ids []int64, status, detail string) error {
	return s.Tx(func(tx *sql.Tx) error {
		for _, id := range ids {
			if _, err := tx.Exec(`UPDATE deliveries SET status=?, detail=? WHERE id=?`, status, Clean(detail), id); err != nil {
				return err
			}
		}
		return nil
	})
}

// RequeueDeliveries moves deliveries that a stopped daemon left in gating back to
// pending, so the next gate check gets them.
func (s *Store) RequeueDeliveries() (int, error) {
	res, err := s.DB.Exec(`UPDATE deliveries SET status=? WHERE status=?`, DeliveryPending, DeliveryGating)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// LastDeliveryAt returns the time of the newest delivery of a forward entry, in Unix
// seconds, and 0 when there is none. A rejected, duplicate, failed, known, or queue-full
// row does not count: the forwarder did not reach a job with it.
func (s *Store) LastDeliveryAt(repo string) int64 {
	if repo == "" {
		return 0
	}
	var at int64
	s.DB.QueryRow(`SELECT COALESCE(MAX(at),0) FROM deliveries WHERE repo=? AND status IN (?,?,?,?,?)`,
		repo, DeliveryPending, DeliveryGating, DeliveryAccepted, DeliveryFiltered, DeliveryUnrouted).Scan(&at)
	return at
}

// PruneDeliveries removes the deliveries older than cutoff that no gate check still needs.
func (s *Store) PruneDeliveries(cutoff time.Time) error {
	_, err := s.DB.Exec(`DELETE FROM deliveries WHERE at<? AND status NOT IN (?,?)`, cutoff.Unix(), DeliveryPending, DeliveryGating)
	return err
}
