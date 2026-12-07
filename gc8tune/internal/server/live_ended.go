package server

import (
	"errors"

	"gc8tune/internal/ssm"
)

// errLinkEnded is what a request gets that would go out to the port of a
// link that has been ended (Disconnect, or connecting again).
var errLinkEnded = errors.New("the link has been ended (Disconnect, or a new Connect); nothing more is sent")

// endedPort is the port of a link. Once the link has been ended (its stop
// channel is closed), it refuses every write, whatever the loop that sends
// knows: an identification under way asks the ECU no more, and neither does
// a reading. The break that ends a continuous read the program started
// itself (InterruptStream, see endedStreamPort) is let through: that is
// what it is for, and the loop sends it on its way out.
type endedPort struct {
	ssm.Port
	stop <-chan struct{}
}

func (p endedPort) Write(b []byte) (int, error) {
	select {
	case <-p.stop:
		return 0, errLinkEnded
	default:
	}
	return p.Port.Write(b)
}

// endedStreamPort is an endedPort whose line can be interrupted (see
// ssm.StreamPort).
type endedStreamPort struct {
	endedPort
	line ssm.StreamPort
}

func (p endedStreamPort) InterruptStream() error { return p.line.InterruptStream() }

// untilEnded returns p as the port of the link that stop belongs to.
func untilEnded(p ssm.Port, stop <-chan struct{}) ssm.Port {
	ended := endedPort{Port: p, stop: stop}
	if line, ok := p.(ssm.StreamPort); ok {
		return endedStreamPort{endedPort: ended, line: line}
	}
	return ended
}
