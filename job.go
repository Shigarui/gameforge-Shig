package main

import "context"

// runJob runs work in the background with the window blocked and the Cancel
// button on. Only one job runs at a time: check u.busy first. work sets the
// status line it ends with; a cancelled job is logged here. It returns what
// to do on the GUI thread once the window is free again, or nil; that is
// told whether the job was cancelled.
func (u *ui) runJob(work func(ctx context.Context) func(cancelled bool)) {
	ctx, cancel := context.WithCancel(context.Background())
	u.cancelMerge = cancel
	u.setBusy(true)
	enable(u.cancelBtn, true)
	go func() {
		defer u.recoverPanic()
		defer cancel()
		then := work(ctx)
		u.setProgress(0)
		cancelled := ctx.Err() != nil // before the deferred cancel
		if cancelled {
			u.logf("log.cancelled")
		}
		onGUI(func() {
			u.endJob()
			if then != nil && !u.closing {
				then(cancelled)
			}
		})
	}()
}

// endJob frees the window after a background job, on the GUI thread, and
// closes it if quit was waiting for the job.
func (u *ui) endJob() {
	u.cancelMerge = nil
	enable(u.cancelBtn, false)
	u.setBusy(false)
	u.flush()
	if u.closing {
		u.close()
	}
}
