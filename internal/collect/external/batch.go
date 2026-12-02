package external

import (
	"context"
	"os/exec"
)

// RunBatch supervises a local file-conversion worker and its subprocesses
// with the same Windows job or Unix process group as collectors.
func RunBatch(ctx context.Context, cmd *exec.Cmd) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cmd.SysProcAttr = sysProcAttr()
	if err := cmd.Start(); err != nil {
		return err
	}
	job, err := attachJob(cmd.Process)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return err
	}
	defer job.close()
	stop := context.AfterFunc(ctx, func() { job.terminate(exitKilled) })
	defer stop()
	err = cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}
