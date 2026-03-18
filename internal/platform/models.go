package platform

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"
)

type StringList []string

func (s StringList) Value() (driver.Value, error) {
	if s == nil {
		return "[]", nil
	}
	data, err := json.Marshal([]string(s))
	if err != nil {
		return nil, err
	}
	return string(data), nil
}

func (s *StringList) Scan(value any) error {
	if value == nil {
		*s = StringList{}
		return nil
	}

	var raw []byte
	switch typed := value.(type) {
	case []byte:
		raw = typed
	case string:
		raw = []byte(typed)
	default:
		return fmt.Errorf("不支持的 StringList 类型: %T", value)
	}

	var items []string
	if len(raw) == 0 {
		*s = StringList{}
		return nil
	}
	if err := json.Unmarshal(raw, &items); err != nil {
		return err
	}
	*s = StringList(items)
	return nil
}

type Role string

const (
	RoleAdmin     Role = "admin"
	RoleWorker    Role = "worker"
	RoleVolunteer Role = "volunteer"
	RoleFamily    Role = "family"
)

type User struct {
	ID           string    `gorm:"primaryKey;size:64" json:"id"`
	Name         string    `gorm:"size:64;not null" json:"name"`
	Phone        string    `gorm:"size:32;not null;uniqueIndex" json:"phone"`
	PasswordHash string    `gorm:"column:password_hash;size:255;not null" json:"-"`
	Role         Role      `gorm:"size:32;not null;index" json:"role"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (User) TableName() string { return "app_user" }

type ElderProfile struct {
	ID               string     `gorm:"primaryKey;size:64" json:"id"`
	Name             string     `gorm:"size:64;not null" json:"name"`
	Age              int        `gorm:"not null" json:"age"`
	Address          string     `gorm:"size:255;not null" json:"address"`
	Community        string     `gorm:"size:128;not null;index" json:"community"`
	LivingSituation  string     `gorm:"size:128;not null" json:"living_situation"`
	EmergencyContact string     `gorm:"size:128;not null" json:"emergency_contact"`
	RiskTags         StringList `gorm:"type:json;not null" json:"risk_tags"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

func (ElderProfile) TableName() string { return "elder_profile" }

type FamilyBinding struct {
	ID        string    `gorm:"primaryKey;size:64" json:"id"`
	ElderID   string    `gorm:"size:64;not null;index" json:"elder_id"`
	FamilyID  string    `gorm:"size:64;not null;index" json:"family_id"`
	Relation  string    `gorm:"size:64;not null" json:"relation"`
	CreatedBy string    `gorm:"size:64;not null" json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (FamilyBinding) TableName() string { return "elder_family_bind" }

type CarePlan struct {
	ID             string     `gorm:"primaryKey;size:64" json:"id"`
	ElderID        string     `gorm:"size:64;not null;uniqueIndex" json:"elder_id"`
	Frequency      string     `gorm:"size:64;not null" json:"frequency"`
	Method         string     `gorm:"size:64;not null" json:"method"`
	OwnerID        string     `gorm:"size:64;not null;index" json:"owner_id"`
	NextVisitAt    time.Time  `gorm:"index" json:"next_visit_at"`
	HolidayCare    bool       `json:"holiday_care"`
	IsCanceled     bool       `gorm:"not null;default:false;index" json:"is_canceled"`
	CanceledAt     *time.Time `gorm:"index" json:"canceled_at"`
	CanceledByID   string     `gorm:"size:64" json:"canceled_by_id"`
	CanceledByName string     `gorm:"size:64" json:"canceled_by_name"`
	CreatedAt      time.Time  `json:"created_at"`
	LastModified   time.Time  `json:"last_modified"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

func (CarePlan) TableName() string { return "care_plan" }

type VisitRecord struct {
	ID            string    `gorm:"primaryKey;size:64" json:"id"`
	ElderID       string    `gorm:"size:64;not null;index" json:"elder_id"`
	VisitorID     string    `gorm:"size:64;not null" json:"visitor_id"`
	VisitorName   string    `gorm:"size:64;not null" json:"visitor_name"`
	VisitAt       time.Time `gorm:"index" json:"visit_at"`
	Method        string    `gorm:"size:32;not null" json:"method"`
	Summary       string    `gorm:"type:text;not null" json:"summary"`
	Status        string    `gorm:"size:32;not null" json:"status"`
	NeedFollowUp  bool      `json:"need_follow_up"`
	ServiceNeeded string    `gorm:"size:128;not null" json:"service_needed"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func (VisitRecord) TableName() string { return "visit_record" }

type TicketStatus string

const (
	TicketSubmitted TicketStatus = "submitted"
	TicketReviewing TicketStatus = "reviewing"
	TicketAssigned  TicketStatus = "assigned"
	TicketDoing     TicketStatus = "doing"
	TicketDone      TicketStatus = "done"
	TicketClosed    TicketStatus = "closed"
)

type ServiceTicket struct {
	ID              string       `gorm:"primaryKey;size:64" json:"id"`
	ElderID         string       `gorm:"size:64;not null;index" json:"elder_id"`
	RequesterID     string       `gorm:"size:64;not null" json:"requester_id"`
	RequesterName   string       `gorm:"size:64;not null" json:"requester_name"`
	Type            string       `gorm:"size:64;not null" json:"type"`
	Description     string       `gorm:"type:text;not null" json:"description"`
	Priority        string       `gorm:"size:32;not null" json:"priority"`
	Status          TicketStatus `gorm:"size:32;not null;index" json:"status"`
	ClosureReason   string       `gorm:"size:32" json:"closure_reason"`
	AssignedToID    string       `gorm:"size:64" json:"assigned_to_id"`
	AssignedToName  string       `gorm:"size:64" json:"assigned_to_name"`
	DueAt           time.Time    `gorm:"index" json:"due_at"`
	CompletionNotes string       `gorm:"type:text" json:"completion_notes"`
	PendingStatus   TicketStatus `gorm:"size:32" json:"pending_status"`
	PendingRemark   string       `gorm:"type:text" json:"pending_remark"`
	PendingByID     string       `gorm:"size:64" json:"pending_by_id"`
	PendingByName   string       `gorm:"size:64" json:"pending_by_name"`
	PendingAt       *time.Time   `gorm:"index" json:"pending_at"`
	CreatedAt       time.Time    `json:"created_at"`
	UpdatedAt       time.Time    `json:"updated_at"`
}

func (ServiceTicket) TableName() string { return "service_ticket" }

type TicketActionLog struct {
	ID        string    `gorm:"primaryKey;size:64" json:"id"`
	TicketID  string    `gorm:"size:64;not null;index" json:"ticket_id"`
	ActorID   string    `gorm:"size:64;not null" json:"actor_id"`
	ActorName string    `gorm:"size:64;not null" json:"actor_name"`
	Action    string    `gorm:"size:128;not null" json:"action"`
	Remark    string    `gorm:"type:text;not null" json:"remark"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (TicketActionLog) TableName() string { return "ticket_action_log" }

type AlertRule struct {
	ID                    uint      `gorm:"primaryKey" json:"id"`
	NoVisitDays           int       `gorm:"not null" json:"no_visit_days"`
	TicketOverdueHours    int       `gorm:"not null" json:"ticket_overdue_hours"`
	ConsecutiveBadRecords int       `gorm:"not null" json:"consecutive_bad_records"`
	CreatedAt             time.Time `json:"created_at"`
	UpdatedAt             time.Time `json:"updated_at"`
}

func (AlertRule) TableName() string { return "alert_rule" }

type AlertLevel string

const (
	AlertInfo     AlertLevel = "info"
	AlertWarning  AlertLevel = "warning"
	AlertCritical AlertLevel = "critical"
)

type AlertMessage struct {
	ID         string     `gorm:"primaryKey;size:64" json:"id"`
	Title      string     `gorm:"size:128;not null" json:"title"`
	Content    string     `gorm:"type:text;not null" json:"content"`
	Level      AlertLevel `gorm:"size:32;not null;index" json:"level"`
	TargetRole Role       `gorm:"size:32;not null;index" json:"target_role"`
	SourceType string     `gorm:"size:32;not null" json:"source_type"`
	SourceID   string     `gorm:"size:64;not null" json:"source_id"`
	Read       bool       `gorm:"column:is_read" json:"read"`
	Auto       bool       `gorm:"column:is_auto_generated;index" json:"auto"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

func (AlertMessage) TableName() string { return "alert_message" }

type AlertReadRecord struct {
	ID        string    `gorm:"primaryKey;size:64" json:"id"`
	AlertID   string    `gorm:"size:64;not null;uniqueIndex:idx_alert_user" json:"alert_id"`
	UserID    string    `gorm:"size:64;not null;uniqueIndex:idx_alert_user" json:"user_id"`
	ReadAt    time.Time `gorm:"not null;index" json:"read_at"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (AlertReadRecord) TableName() string { return "alert_read_record" }

type DataSnapshot struct {
	Users         []User            `json:"users"`
	Elders        []ElderProfile    `json:"elders"`
	Bindings      []FamilyBinding   `json:"bindings"`
	Plans         []CarePlan        `json:"plans"`
	Visits        []VisitRecord     `json:"visits"`
	Tickets       []ServiceTicket   `json:"tickets"`
	TicketLogs    []TicketActionLog `json:"ticket_logs"`
	Alerts        []AlertMessage    `json:"alerts"`
	AlertReads    []AlertReadRecord `json:"alert_reads"`
	AlertRule     AlertRule         `json:"alert_rule"`
	LastGenerated time.Time         `json:"last_generated"`
}
