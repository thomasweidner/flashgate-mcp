//go:build !windows

package agentskill

func (p stagePublication) moveStage(move skillMove) (error, bool) {
	return p.firstMove(move)
}
