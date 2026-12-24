package model

type User struct {
	UserID      uint   `gorm:"column:user_id;primaryKey;autoIncrement"`
	Name        string `gorm:"column:name"`
	Email       string `gorm:"column:email"`
	PhoneNumber string `gorm:"column:phone_number"`
	LineUserID  string `gorm:"column:line_user_id;uniqueIndex"`
}

func (User) TableName() string {
	return "users"
}
