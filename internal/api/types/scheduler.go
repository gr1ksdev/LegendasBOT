package types

type CreateScheduleRequest struct {
	ChannelID    int64  `json:"channelId" binding:"required"`
	ScheduleType string `json:"scheduleType" binding:"required,oneof=once daily weekly queue interval"`
	ScheduleTime string `json:"scheduleTime"`
	ScheduledAt  string `json:"scheduledAt"`
	ScheduleDays []int  `json:"scheduleDays"`
	RepeatUntil  string `json:"repeatUntil"`
	IntervalMin  int    `json:"intervalMin"`
	WindowStart  string `json:"windowStart"`
	WindowEnd    string `json:"windowEnd"`
	// QueueGroupID/QueuePosition (tipo queue): vazios = grupo
	// estável do dono+canal e próxima posição livre.
	QueueGroupID  string `json:"queueGroupId"`
	QueuePosition int    `json:"queuePosition"`
	LoopQueue     bool   `json:"loopQueue"`
	PinMessage    bool   `json:"pinMessage"`
	AutoDeleteMin int    `json:"autoDeleteMin"`
}

type UpdateScheduleStatusRequest struct {
	Status string `json:"status" binding:"required,oneof=paused pending cancelled"`
}

type EditScheduleRequest struct {
	// Tipo/data/hora: scheduleType once usa scheduledAt (RFC3339),
	// daily usa scheduleTime, weekly usa scheduleTime + weekday
	// (0=domingo) ou scheduleDays, interval usa intervalMin +
	// windowStart/windowEnd. nextRunAt é o campo histórico: sem
	// scheduleType, só move o próximo disparo.
	ScheduleType  string  `json:"scheduleType"`
	ScheduledAt   string  `json:"scheduledAt"`
	Weekday       *int    `json:"weekday"`
	ScheduleDays  []int   `json:"scheduleDays"`
	NextRunAt     string  `json:"nextRunAt"`
	ScheduleTime  string  `json:"scheduleTime"`
	IntervalMin   *int    `json:"intervalMin"`
	WindowStart   *string `json:"windowStart"`
	WindowEnd     *string `json:"windowEnd"`
	PinMessage    *bool   `json:"pinMessage"`
	AutoDeleteMin *int    `json:"autoDeleteMin"`
}
