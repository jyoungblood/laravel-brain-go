package models

type User struct {
	ID    int64
	Posts []Post `model:"has_many"`
}
type Post struct {
	ID     int64
	UserID int64
	User   *User `model:"belongs_to"`
}
