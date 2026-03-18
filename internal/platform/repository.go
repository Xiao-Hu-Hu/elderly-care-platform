package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/redis/go-redis/v9"
	gmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const snapshotCacheKey = "eldercare:snapshot"

var ErrPlanAlreadyCanceled = errors.New("关怀计划已取消")

const (
	ticketTypeCarePlan       = "关怀计划"
	ticketClosureCompleted   = "completed"
	ticketClosureCancelled   = "cancelled"
	ticketCancelRemarkFamily = "工单已被家属取消"
)

var ErrPhoneAlreadyExists = errors.New("手机号已被注册")
var ErrPlanAlreadyExists = errors.New("该老人已存在关怀计划")

type Repository interface {
	Snapshot() DataSnapshot
	GetUserByID(userID string) (User, error)
	GetUserByPhone(phone string) (User, error)
	RegisterUser(user User) error
	AddElder(elder ElderProfile, familyID string) error
	UpdateElder(elder ElderProfile) error
	DeleteElder(elderID string) error
	AddPlan(plan CarePlan, creator User) error
	UpdatePlan(plan CarePlan) error
	CancelPlan(planID string, actor User) error
	AddVisit(visit VisitRecord) error
	AddTicket(ticket ServiceTicket) error
	AdvanceTicket(ticketID string, status TicketStatus, actor User, remark string) error
	RequestTicketStatusChange(ticketID string, status TicketStatus, actor User, remark string) error
	ReviewTicketStatusChange(ticketID string, approve bool, actor User, remark string) error
	PublishAlert(alert AlertMessage) error
	MarkAlertRead(alertID, userID string) error
}

type GormRepository struct {
	db    *gorm.DB
	redis *redis.Client
}

func NewRepository(cfg Config) (Repository, error) {
	if err := ensureDatabaseExists(cfg); err != nil {
		return nil, err
	}

	db, err := gorm.Open(gmysql.Open(cfg.MySQLDSN()), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, err
	}

	repo := &GormRepository{db: db}
	if cfg.RedisAddr != "" {
		repo.redis = redis.NewClient(&redis.Options{
			Addr:     cfg.RedisAddr,
			Password: cfg.RedisPassword,
			DB:       cfg.RedisDB,
		})
	}

	if err := repo.migrate(); err != nil {
		return nil, err
	}
	if err := repo.seedIfEmpty(); err != nil {
		return nil, err
	}
	if err := repo.ensureUserPasswords(); err != nil {
		return nil, err
	}
	if err := repo.ensurePlanTickets(); err != nil {
		return nil, err
	}
	if err := repo.refreshAlerts(context.Background()); err != nil {
		return nil, err
	}
	return repo, nil
}

func ensureDatabaseExists(cfg Config) error {
	sqlDB, err := sql.Open("mysql", cfg.BaseMySQLDSN())
	if err != nil {
		return err
	}
	defer sqlDB.Close()

	if err := sqlDB.Ping(); err != nil {
		return err
	}

	_, err = sqlDB.Exec("CREATE DATABASE IF NOT EXISTS `" + cfg.MySQLDatabase + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci")
	return err
}

func (r *GormRepository) migrate() error {
	return r.db.AutoMigrate(
		&User{},
		&ElderProfile{},
		&FamilyBinding{},
		&CarePlan{},
		&VisitRecord{},
		&ServiceTicket{},
		&TicketActionLog{},
		&AlertRule{},
		&AlertMessage{},
		&AlertReadRecord{},
	)
}

func (r *GormRepository) Snapshot() DataSnapshot {
	ctx := context.Background()
	if r.redis != nil {
		if cached, err := r.redis.Get(ctx, snapshotCacheKey).Result(); err == nil && cached != "" {
			var snapshot DataSnapshot
			if json.Unmarshal([]byte(cached), &snapshot) == nil {
				return snapshot
			}
		}
	}

	snapshot, err := r.loadSnapshot()
	if err != nil {
		return DataSnapshot{}
	}
	if r.redis != nil {
		if data, err := json.Marshal(snapshot); err == nil {
			_ = r.redis.Set(ctx, snapshotCacheKey, data, 2*time.Minute).Err()
		}
	}
	return snapshot
}

func (r *GormRepository) GetUserByID(userID string) (User, error) {
	var user User
	err := r.db.Where("id = ?", userID).First(&user).Error
	return user, err
}

func (r *GormRepository) GetUserByPhone(phone string) (User, error) {
	var user User
	err := r.db.Where("phone = ?", phone).First(&user).Error
	return user, err
}

func (r *GormRepository) RegisterUser(user User) error {
	if user.ID == "" {
		user.ID = newID("user")
	}
	err := r.db.Create(&user).Error
	if isDuplicatePhoneError(err) {
		return ErrPhoneAlreadyExists
	}
	if err != nil {
		return err
	}
	return r.invalidateCache(context.Background())
}

func (r *GormRepository) AddElder(elder ElderProfile, familyID string) error {
	elder.ID = newID("elder")
	elder.RiskTags = cleanupTags(elder.RiskTags)
	return r.afterMutation(r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&elder).Error; err != nil {
			return err
		}
		if familyID != "" {
			bind := FamilyBinding{
				ID:        newID("bind"),
				ElderID:   elder.ID,
				FamilyID:  familyID,
				Relation:  "家属",
				CreatedBy: familyID,
			}
			if err := tx.Create(&bind).Error; err != nil {
				return err
			}
		}
		return nil
	}))
}

func (r *GormRepository) UpdateElder(elder ElderProfile) error {
	elder.RiskTags = cleanupTags(elder.RiskTags)
	return r.afterMutation(r.db.Model(&ElderProfile{}).
		Where("id = ?", elder.ID).
		Updates(map[string]any{
			"name":              elder.Name,
			"age":               elder.Age,
			"address":           elder.Address,
			"community":         elder.Community,
			"living_situation":  elder.LivingSituation,
			"emergency_contact": elder.EmergencyContact,
			"risk_tags":         elder.RiskTags,
			"updated_at":        time.Now(),
		}).Error)
}

func (r *GormRepository) DeleteElder(elderID string) error {
	return r.afterMutation(r.db.Transaction(func(tx *gorm.DB) error {
		var ticketIDs []string
		if err := tx.Model(&ServiceTicket{}).Where("elder_id = ?", elderID).Pluck("id", &ticketIDs).Error; err != nil {
			return err
		}

		alertQuery := tx.Model(&AlertMessage{}).Where("source_type = ? AND source_id = ?", "elder", elderID)
		if len(ticketIDs) > 0 {
			alertQuery = alertQuery.Or("source_type = ? AND source_id IN ?", "ticket", ticketIDs)
		}

		var alertIDs []string
		if err := alertQuery.Pluck("id", &alertIDs).Error; err != nil {
			return err
		}
		if len(alertIDs) > 0 {
			if err := tx.Where("alert_id IN ?", alertIDs).Delete(&AlertReadRecord{}).Error; err != nil {
				return err
			}
			if err := tx.Where("id IN ?", alertIDs).Delete(&AlertMessage{}).Error; err != nil {
				return err
			}
		}

		if len(ticketIDs) > 0 {
			if err := tx.Where("ticket_id IN ?", ticketIDs).Delete(&TicketActionLog{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("elder_id = ?", elderID).Delete(&ServiceTicket{}).Error; err != nil {
			return err
		}
		if err := tx.Where("elder_id = ?", elderID).Delete(&VisitRecord{}).Error; err != nil {
			return err
		}
		if err := tx.Where("elder_id = ?", elderID).Delete(&CarePlan{}).Error; err != nil {
			return err
		}
		if err := tx.Where("elder_id = ?", elderID).Delete(&FamilyBinding{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", elderID).Delete(&ElderProfile{}).Error
	}))
}

func (r *GormRepository) AddPlan(plan CarePlan, creator User) error {
	plan.ID = newID("plan")
	plan.LastModified = time.Now()

	return r.afterMutation(r.db.Transaction(func(tx *gorm.DB) error {
		var existing CarePlan
		err := tx.Where("elder_id = ?", plan.ElderID).First(&existing).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			if err := tx.Create(&plan).Error; err != nil {
				if isDuplicatePlanError(err) {
					return ErrPlanAlreadyExists
				}
				return err
			}
			return r.syncPlanTicket(tx, plan, creator)
		case err != nil:
			return err
		case !existing.IsCanceled:
			return ErrPlanAlreadyExists
		default:
			now := time.Now()
			if err := tx.Model(&CarePlan{}).
				Where("id = ?", existing.ID).
				Updates(map[string]any{
					"frequency":        plan.Frequency,
					"method":           plan.Method,
					"owner_id":         plan.OwnerID,
					"next_visit_at":    plan.NextVisitAt,
					"holiday_care":     plan.HolidayCare,
					"is_canceled":      false,
					"canceled_at":      nil,
					"canceled_by_id":   "",
					"canceled_by_name": "",
					"last_modified":    now,
					"updated_at":       now,
				}).Error; err != nil {
				return err
			}
			existing.Frequency = plan.Frequency
			existing.Method = plan.Method
			existing.OwnerID = plan.OwnerID
			existing.NextVisitAt = plan.NextVisitAt
			existing.HolidayCare = plan.HolidayCare
			existing.IsCanceled = false
			existing.CanceledAt = nil
			existing.CanceledByID = ""
			existing.CanceledByName = ""
			existing.LastModified = now
			return r.syncPlanTicket(tx, existing, creator)
		}
	}))
}

func (r *GormRepository) UpdatePlan(plan CarePlan) error {
	now := time.Now()
	return r.afterMutation(r.db.Transaction(func(tx *gorm.DB) error {
		var existing CarePlan
		if err := tx.Where("id = ?", plan.ID).First(&existing).Error; err != nil {
			return err
		}
		if existing.IsCanceled {
			return ErrPlanAlreadyCanceled
		}

		if err := tx.Model(&CarePlan{}).
			Where("id = ?", plan.ID).
			Updates(map[string]any{
				"frequency":     plan.Frequency,
				"method":        plan.Method,
				"owner_id":      plan.OwnerID,
				"next_visit_at": plan.NextVisitAt,
				"holiday_care":  plan.HolidayCare,
				"last_modified": now,
				"updated_at":    now,
			}).Error; err != nil {
			return err
		}

		existing.Frequency = plan.Frequency
		existing.Method = plan.Method
		existing.OwnerID = plan.OwnerID
		existing.NextVisitAt = plan.NextVisitAt
		existing.HolidayCare = plan.HolidayCare
		existing.LastModified = now
		return r.syncPlanTicket(tx, existing, User{})
	}))
}

func (r *GormRepository) CancelPlan(planID string, actor User) error {
	now := time.Now()
	return r.afterMutation(r.db.Transaction(func(tx *gorm.DB) error {
		var plan CarePlan
		if err := tx.Where("id = ?", planID).First(&plan).Error; err != nil {
			return err
		}
		if plan.IsCanceled {
			return ErrPlanAlreadyCanceled
		}

		if err := tx.Model(&CarePlan{}).
			Where("id = ?", planID).
			Updates(map[string]any{
				"is_canceled":      true,
				"canceled_at":      now,
				"canceled_by_id":   actor.ID,
				"canceled_by_name": actor.Name,
				"last_modified":    now,
				"updated_at":       now,
			}).Error; err != nil {
			return err
		}

		var ticket ServiceTicket
		err := tx.Where("elder_id = ? AND type = ?", plan.ElderID, ticketTypeCarePlan).First(&ticket).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}

		if err := tx.Model(&ServiceTicket{}).
			Where("id = ?", ticket.ID).
			Updates(map[string]any{
				"status":           TicketClosed,
				"closure_reason":   ticketClosureCancelled,
				"completion_notes": ticketCancelRemarkFamily,
				"pending_status":   "",
				"pending_remark":   "",
				"pending_by_id":    "",
				"pending_by_name":  "",
				"pending_at":       nil,
				"updated_at":       now,
			}).Error; err != nil {
			return err
		}

		logItem := TicketActionLog{
			ID:        newID("log"),
			TicketID:  ticket.ID,
			ActorID:   actor.ID,
			ActorName: actor.Name,
			Action:    "家属取消关怀计划",
			Remark:    ticketCancelRemarkFamily,
		}
		return tx.Create(&logItem).Error
	}))
}

func (r *GormRepository) AddVisit(visit VisitRecord) error {
	visit.ID = newID("visit")
	now := time.Now()
	return r.afterMutation(r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&visit).Error; err != nil {
			return err
		}

		var plans []CarePlan
		if err := tx.Where("elder_id = ? AND is_canceled = ?", visit.ElderID, false).Find(&plans).Error; err != nil {
			return err
		}
		for _, plan := range plans {
			plan.NextVisitAt = nextVisitTime(plan.Frequency, visit.VisitAt)
			plan.LastModified = now
			if err := tx.Model(&CarePlan{}).Where("id = ?", plan.ID).Updates(map[string]any{
				"next_visit_at": plan.NextVisitAt,
				"last_modified": plan.LastModified,
				"updated_at":    now,
			}).Error; err != nil {
				return err
			}
			if err := tx.Model(&ServiceTicket{}).
				Where("elder_id = ? AND type = ?", plan.ElderID, ticketTypeCarePlan).
				Updates(map[string]any{
					"due_at":     plan.NextVisitAt,
					"updated_at": now,
				}).Error; err != nil {
				return err
			}
		}
		return nil
	}))
}

func (r *GormRepository) AddTicket(ticket ServiceTicket) error {
	ticket.ID = newID("ticket")
	return r.afterMutation(r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&ticket).Error; err != nil {
			return err
		}
		logItem := TicketActionLog{
			ID:        newID("log"),
			TicketID:  ticket.ID,
			ActorID:   ticket.RequesterID,
			ActorName: ticket.RequesterName,
			Action:    "创建工单",
			Remark:    ticket.Description,
		}
		return tx.Create(&logItem).Error
	}))
}

func (r *GormRepository) AdvanceTicket(ticketID string, status TicketStatus, actor User, remark string) error {
	now := time.Now()
	return r.afterMutation(r.db.Transaction(func(tx *gorm.DB) error {
		update := map[string]any{
			"status":          status,
			"updated_at":      now,
			"pending_status":  "",
			"pending_remark":  "",
			"pending_by_id":   "",
			"pending_by_name": "",
			"pending_at":      nil,
		}
		if actor.Role == RoleWorker || actor.Role == RoleVolunteer {
			update["assigned_to_id"] = actor.ID
			update["assigned_to_name"] = actor.Name
		}
		if status == TicketDone || status == TicketClosed {
			update["completion_notes"] = remark
			update["closure_reason"] = ticketClosureCompleted
		} else {
			update["closure_reason"] = ""
		}
		if err := tx.Model(&ServiceTicket{}).Where("id = ?", ticketID).Updates(update).Error; err != nil {
			return err
		}
		logItem := TicketActionLog{
			ID:        newID("log"),
			TicketID:  ticketID,
			ActorID:   actor.ID,
			ActorName: actor.Name,
			Action:    "状态更新为 " + string(status),
			Remark:    remark,
		}
		return tx.Create(&logItem).Error
	}))
}

func (r *GormRepository) RequestTicketStatusChange(ticketID string, status TicketStatus, actor User, remark string) error {
	now := time.Now()
	return r.afterMutation(r.db.Transaction(func(tx *gorm.DB) error {
		var ticket ServiceTicket
		if err := tx.Where("id = ?", ticketID).First(&ticket).Error; err != nil {
			return err
		}
		if ticket.PendingStatus != "" {
			return errors.New("当前工单已有待审批的状态申请")
		}
		if ticket.Status == status {
			return errors.New("申请状态与当前状态一致")
		}

		if err := tx.Model(&ServiceTicket{}).Where("id = ?", ticketID).Updates(map[string]any{
			"pending_status":  status,
			"pending_remark":  remark,
			"pending_by_id":   actor.ID,
			"pending_by_name": actor.Name,
			"pending_at":      now,
			"updated_at":      now,
		}).Error; err != nil {
			return err
		}

		logItem := TicketActionLog{
			ID:        newID("log"),
			TicketID:  ticketID,
			ActorID:   actor.ID,
			ActorName: actor.Name,
			Action:    "申请状态变更为 " + string(status),
			Remark:    remark,
		}
		return tx.Create(&logItem).Error
	}))
}

func (r *GormRepository) ReviewTicketStatusChange(ticketID string, approve bool, actor User, remark string) error {
	now := time.Now()
	return r.afterMutation(r.db.Transaction(func(tx *gorm.DB) error {
		var ticket ServiceTicket
		if err := tx.Where("id = ?", ticketID).First(&ticket).Error; err != nil {
			return err
		}
		if ticket.PendingStatus == "" {
			return errors.New("当前工单没有待审批的状态申请")
		}

		update := map[string]any{
			"pending_status":  "",
			"pending_remark":  "",
			"pending_by_id":   "",
			"pending_by_name": "",
			"pending_at":      nil,
			"updated_at":      now,
		}

		action := "驳回状态申请"
		logRemark := remark
		if approve {
			update["status"] = ticket.PendingStatus
			if ticket.PendingStatus == TicketDone || ticket.PendingStatus == TicketClosed {
				update["completion_notes"] = ticket.PendingRemark
				update["closure_reason"] = ticketClosureCompleted
			} else {
				update["closure_reason"] = ""
			}
			action = "审批通过，状态更新为 " + string(ticket.PendingStatus)
			logRemark = strings.TrimSpace(strings.Join([]string{ticket.PendingRemark, remark}, "；"))
		}

		if err := tx.Model(&ServiceTicket{}).Where("id = ?", ticketID).Updates(update).Error; err != nil {
			return err
		}

		logItem := TicketActionLog{
			ID:        newID("log"),
			TicketID:  ticketID,
			ActorID:   actor.ID,
			ActorName: actor.Name,
			Action:    action,
			Remark:    strings.TrimSpace(logRemark),
		}
		return tx.Create(&logItem).Error
	}))
}

func (r *GormRepository) PublishAlert(alert AlertMessage) error {
	if alert.ID == "" {
		alert.ID = newID("alert")
	}
	alert.Auto = false
	return r.afterMutation(r.db.Create(&alert).Error)
}

func (r *GormRepository) MarkAlertRead(alertID, userID string) error {
	record := AlertReadRecord{
		ID:      newID("alert-read"),
		AlertID: alertID,
		UserID:  userID,
		ReadAt:  time.Now(),
	}
	if err := r.db.Where("alert_id = ? AND user_id = ?", alertID, userID).
		Assign(map[string]any{"read_at": record.ReadAt}).
		FirstOrCreate(&record).Error; err != nil {
		return err
	}
	return r.invalidateCache(context.Background())
}

func (r *GormRepository) afterMutation(err error) error {
	if err != nil {
		return err
	}
	if err := r.refreshAlerts(context.Background()); err != nil {
		return err
	}
	return r.invalidateCache(context.Background())
}

func (r *GormRepository) refreshAlerts(ctx context.Context) error {
	snapshot, err := r.loadSnapshotWithoutAlerts()
	if err != nil {
		return err
	}
	alerts := computeAlerts(snapshot, time.Now())
	return r.db.Transaction(func(tx *gorm.DB) error {
		for _, alert := range alerts {
			var existing AlertMessage
			err := tx.Where("id = ?", alert.ID).First(&existing).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				if err := tx.Create(&alert).Error; err != nil {
					return err
				}
				continue
			}
			if err != nil {
				return err
			}
			if err := tx.Model(&AlertMessage{}).Where("id = ?", alert.ID).Updates(map[string]any{
				"title":       alert.Title,
				"content":     alert.Content,
				"level":       alert.Level,
				"target_role": alert.TargetRole,
				"source_type": alert.SourceType,
				"source_id":   alert.SourceID,
				"updated_at":  time.Now(),
			}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *GormRepository) invalidateCache(ctx context.Context) error {
	if r.redis == nil {
		return nil
	}
	return r.redis.Del(ctx, snapshotCacheKey).Err()
}

func (r *GormRepository) seedIfEmpty() error {
	var count int64
	if err := r.db.Model(&User{}).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	snapshot := seedSnapshot()
	snapshot.Alerts = nil
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&snapshot.Users).Error; err != nil {
			return err
		}
		if err := tx.Create(&snapshot.Elders).Error; err != nil {
			return err
		}
		if err := tx.Create(&snapshot.Bindings).Error; err != nil {
			return err
		}
		if err := tx.Create(&snapshot.Plans).Error; err != nil {
			return err
		}
		if err := tx.Create(&snapshot.Visits).Error; err != nil {
			return err
		}
		if err := tx.Create(&snapshot.Tickets).Error; err != nil {
			return err
		}
		if err := tx.Create(&snapshot.TicketLogs).Error; err != nil {
			return err
		}
		rule := snapshot.AlertRule
		rule.ID = 1
		return tx.Create(&rule).Error
	})
}

func (r *GormRepository) ensureUserPasswords() error {
	passwordHash, err := HashPassword(defaultSeedPassword)
	if err != nil {
		return err
	}
	return r.db.Model(&User{}).
		Where("password_hash = '' OR password_hash IS NULL").
		Update("password_hash", passwordHash).
		Error
}

func (r *GormRepository) ensurePlanTickets() error {
	return r.afterMutation(r.db.Transaction(func(tx *gorm.DB) error {
		var plans []CarePlan
		if err := tx.Find(&plans).Error; err != nil {
			return err
		}
		for _, plan := range plans {
			if plan.IsCanceled {
				continue
			}
			if err := r.syncPlanTicket(tx, plan, User{}); err != nil {
				return err
			}
		}
		return nil
	}))
}

func (r *GormRepository) syncPlanTicket(tx *gorm.DB, plan CarePlan, creator User) error {
	var owner User
	if err := tx.Where("id = ?", plan.OwnerID).First(&owner).Error; err != nil {
		return err
	}

	description := fmt.Sprintf("关怀计划：%s，频率：%s", plan.Method, plan.Frequency)

	var ticket ServiceTicket
	err := tx.Where("elder_id = ? AND type = ?", plan.ElderID, ticketTypeCarePlan).First(&ticket).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		requesterID := creator.ID
		requesterName := creator.Name
		if requesterID == "" {
			requesterID = "system"
			requesterName = "系统"
		}

		newTicket := ServiceTicket{
			ID:             newID("ticket"),
			ElderID:        plan.ElderID,
			RequesterID:    requesterID,
			RequesterName:  requesterName,
			Type:           ticketTypeCarePlan,
			Description:    description,
			Priority:       "中",
			Status:         TicketAssigned,
			AssignedToID:   owner.ID,
			AssignedToName: owner.Name,
			DueAt:          plan.NextVisitAt,
		}
		if err := tx.Create(&newTicket).Error; err != nil {
			return err
		}
		logItem := TicketActionLog{
			ID:        newID("log"),
			TicketID:  newTicket.ID,
			ActorID:   requesterID,
			ActorName: requesterName,
			Action:    "创建工单",
			Remark:    "由关怀计划自动生成",
		}
		return tx.Create(&logItem).Error
	}
	if err != nil {
		return err
	}

	updates := map[string]any{
		"description":      description,
		"assigned_to_id":   owner.ID,
		"assigned_to_name": owner.Name,
		"due_at":           plan.NextVisitAt,
		"updated_at":       time.Now(),
	}
	if ticket.Status == TicketClosed && ticket.ClosureReason == ticketClosureCancelled {
		updates["status"] = TicketAssigned
		updates["closure_reason"] = ""
		updates["completion_notes"] = ""
	}
	return tx.Model(&ServiceTicket{}).Where("id = ?", ticket.ID).Updates(updates).Error
}

func (r *GormRepository) loadSnapshot() (DataSnapshot, error) {
	snapshot, err := r.loadSnapshotWithoutAlerts()
	if err != nil {
		return snapshot, err
	}
	if err := r.db.Order("created_at desc").Find(&snapshot.Alerts).Error; err != nil {
		return snapshot, err
	}
	if err := r.db.Order("read_at desc").Find(&snapshot.AlertReads).Error; err != nil {
		return snapshot, err
	}
	snapshot.LastGenerated = time.Now()
	return snapshot, nil
}

func (r *GormRepository) loadSnapshotWithoutAlerts() (DataSnapshot, error) {
	var snapshot DataSnapshot
	if err := r.db.Order("role asc, name asc").Find(&snapshot.Users).Error; err != nil {
		return snapshot, err
	}
	if err := r.db.Order("created_at desc").Find(&snapshot.Elders).Error; err != nil {
		return snapshot, err
	}
	if err := r.db.Find(&snapshot.Bindings).Error; err != nil {
		return snapshot, err
	}
	if err := r.db.Order("next_visit_at asc").Find(&snapshot.Plans).Error; err != nil {
		return snapshot, err
	}
	if err := r.db.Order("visit_at desc").Find(&snapshot.Visits).Error; err != nil {
		return snapshot, err
	}
	if err := r.db.Order("updated_at desc").Find(&snapshot.Tickets).Error; err != nil {
		return snapshot, err
	}
	if err := r.db.Order("created_at desc").Find(&snapshot.TicketLogs).Error; err != nil {
		return snapshot, err
	}
	if err := r.db.First(&snapshot.AlertRule, 1).Error; err != nil {
		return snapshot, err
	}
	return snapshot, nil
}

func isDuplicatePhoneError(err error) bool {
	if err == nil {
		return false
	}

	var mysqlErr *mysqlDriver.MySQLError
	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
		return true
	}

	return strings.Contains(strings.ToLower(err.Error()), "duplicate")
}

func isDuplicatePlanError(err error) bool {
	if err == nil {
		return false
	}

	var mysqlErr *mysqlDriver.MySQLError
	if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
		return true
	}

	message := strings.ToLower(err.Error())
	return strings.Contains(message, "duplicate") || strings.Contains(message, "unique")
}
