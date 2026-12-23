package permission

type Permissions struct{ Level string }

func (p *Permissions) Set(level string) { p.Level = level }
