package logging

import "os"

func levelSignals() (<-chan os.Signal, func()) { return nil, func() {} }
