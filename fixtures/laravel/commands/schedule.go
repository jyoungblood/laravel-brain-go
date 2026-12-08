package commands

import (
	"context"
	"go.laravel.com/schedule"
)

func Schedule(ctx context.Context, s *schedule.Schedule) {
	s.Command("orders:count").DailyAt("08:00").WithoutOverlapping().OnOneRunner()
}
