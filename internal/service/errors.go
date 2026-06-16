package service

type AppError struct {
	Status  int
	Message string
	Results []CommandResult
	Result  *CommandResult
}

func (e *AppError) Error() string {
	return e.Message
}
