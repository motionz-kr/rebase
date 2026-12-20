package ssm

import "time"

// The tunnel supervisor is the engine's own binary re-executed as a small
// watchdog between the engine and the AWS CLI. All three live in ONE process group
// led by the supervisor, so the group cannot be recycled while the supervisor is
// alive and a single group signal reaches the CLI and its plugin:
//
//	engine -> supervisor (group leader) -> AWS CLI -> plugin   (CLI, plugin inherit the group)
//
// The engine keeps the write end of a pipe for the lifetime of a tunnel and the
// supervisor reads the other end. When the engine exits for any reason, including
// SIGKILL, the kernel closes the write end and the supervisor tears the group down:
// SIGTERM to the group, a short grace, then SIGKILL to the group, which also ends
// the supervisor itself as its last act. Supervision is only available on unix;
// Windows starts the CLI directly and relies on taskkill.

const (
	// SupervisorFlag must be the first argument of a supervisor invocation.
	SupervisorFlag = "--ssm-supervisor"
	// SupervisorEnv marks an invocation made by the engine. A user typing the flag
	// by hand does not set it and is rejected.
	SupervisorEnv = "REBASE_SSM_SUPERVISOR"

	supervisorControlFD = 3
	// supervisorGrace is how long the CLI may take to exit after the group's SIGTERM.
	supervisorGrace = time.Second
	// supervisorPluginGrace lets the plugin finish after the CLI is gone.
	supervisorPluginGrace = 200 * time.Millisecond

	// cliExitedMarker is written to the supervisor's stdout (the engine's output
	// pipe) the moment the AWS CLI ends, before the group is torn down, so the engine
	// stops handing out a tunnel that is already dying.
	cliExitedMarker = "\nrebase-ssm-supervisor: aws cli exited\n"
	// supervisorStopBudget is how long the engine waits for the supervisor before
	// force-killing it. It stays inside the desktop engine's shutdown grace.
	supervisorStopBudget = 2 * time.Second
)

// IsSupervisorInvocation reports whether os.Args asks for supervisor mode. It only
// inspects the first argument so main can branch before parsing any flag.
func IsSupervisorInvocation(args []string) bool {
	return len(args) > 1 && args[1] == SupervisorFlag
}

// sessionExitingLine is printed by the plugin when the session ends, whether the
// user closed it, TerminateSession was called or AWS expired it as idle.
const sessionExitingLine = "Exiting session with sessionId:"
