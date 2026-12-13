package redis

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	redisclient "github.com/redis/go-redis/v9"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const consoleBanner = "Redis console · database %d\n" +
	"Tab completes a command and shows its syntax · HELP <command> explains one · CLEAR clears the screen.\n"

// modeCommands take over the connection (pub/sub, replication, MONITOR) or
// change its protocol; the console's own tabs cover them.
var modeCommands = map[string]string{
	"SUBSCRIBE":  "use the Channels tab to subscribe",
	"PSUBSCRIBE": "use the Channels tab to subscribe",
	"SSUBSCRIBE": "use the Channels tab to subscribe",
	"MONITOR":    "use the Monitor tab",
	"SYNC":       "replication commands are not available in the console",
	"PSYNC":      "replication commands are not available in the console",
	"HELLO":      "the console keeps its protocol",
	"SELECT":     "use the Database selector to change databases",
}

// commandOutcome is a command the server answered, with what the console
// needs to print and audit it.
type commandOutcome struct {
	name    string
	value   any
	elapsed time.Duration
	status  bool
}

// confirmationError holds a command back until the user confirms it.
type confirmationError struct {
	message string
	// phrase is what the user types to run a dangerous command (its name),
	// as the typed confirmation of critical actions; empty asks y/N.
	phrase string
}

func (e confirmationError) Error() string { return e.message }

// runCommand applies the connection's safety rules to one console line and
// runs it: read-only mode refuses anything that is not a read, dangerous
// commands always need confirmation, and with "require confirmation" every
// write does.
func runCommand(parent context.Context, s *Session, client *redisclient.Client, table *commandTable, line string, confirm bool) (commandOutcome, error) {
	if err := s.ensureOpen(); err != nil {
		return commandOutcome{}, err
	}
	args, err := parseCommand(line)
	if err != nil {
		return commandOutcome{}, err
	}
	if len(args) == 0 {
		return commandOutcome{}, fmt.Errorf("%w: command is empty", plugin.ErrInvalidInput)
	}
	if table.lookup(args) == nil {
		ctx, cancel := commandContext(parent, s)
		table.resolve(ctx, client, args[0])
		cancel()
	}
	out := commandOutcome{name: specName(table, args)}
	if why, ok := modeCommands[table.canonical(args[0])]; ok {
		return out, fmt.Errorf("%w: %s", plugin.ErrInvalidInput, why)
	}
	risk := classifyCommand(table, args)
	if s.opts.ReadOnly && risk != riskRead {
		return out, fmt.Errorf("%w: read-only mode blocks %s", plugin.ErrForbidden, out.name)
	}
	if !confirm && (risk == riskDangerous || (risk == riskWrite && s.opts.RequireConfirm)) {
		return out, confirmationError{message: confirmQuestion(table, out.name, risk), phrase: dangerPhrase(out.name, risk)}
	}
	ctx, cancel := commandContext(parent, s)
	defer cancel()
	values := make([]any, len(args))
	for i, arg := range args {
		values[i] = arg
	}
	start := time.Now()
	out.value, err = client.Do(ctx, values...).Result()
	out.elapsed = time.Since(start)
	if err != nil {
		return out, err
	}
	if len(args) > 1 && table.canonical(args[0]) == "CONFIG" && strings.EqualFold(args[1], "GET") {
		out.value = redactConfig(out.value)
	}
	out.status = isStatusReply(strings.ToUpper(args[0]), out.value, risk == riskRead)
	return out, nil
}

// redactConfig hides credential parameters in a CONFIG GET reply: the
// console never shows a secret the gateway keeps from its users.
func redactConfig(value any) any {
	secret := func(name any) bool {
		n := strings.ToLower(fmt.Sprint(name))
		return strings.Contains(n, "pass") || n == "masterauth"
	}
	switch v := value.(type) {
	case []any:
		out := append([]any(nil), v...)
		for i := 0; i+1 < len(out); i += 2 {
			if secret(out[i]) && fmt.Sprint(out[i+1]) != "" {
				out[i+1] = redactedValue
			}
		}
		return out
	case map[any]any:
		out := make(map[any]any, len(v))
		for k, item := range v {
			if secret(k) && fmt.Sprint(item) != "" {
				item = redactedValue
			}
			out[k] = item
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, item := range v {
			if secret(k) && fmt.Sprint(item) != "" {
				item = redactedValue
			}
			out[k] = item
		}
		return out
	}
	return value
}

const redactedValue = "(redacted)"

func dangerPhrase(name string, risk commandRisk) string {
	if risk != riskDangerous {
		return ""
	}
	return name
}

func confirmQuestion(table *commandTable, name string, risk commandRisk) string {
	what := "changes data"
	if risk == riskDangerous {
		what = "is a dangerous command"
	}
	text := fmt.Sprintf("%s %s.", name, what)
	if spec := table.lookup(strings.Fields(name)); spec != nil && spec.summary != "" {
		text += " " + spec.summary
	}
	return text
}

// serveConsole runs the Redis console on a connection of its own, so MULTI,
// WATCH and CLIENT SETNAME behave as in redis-cli.
func serveConsole(rc *plugin.RequestContext, client plugin.ClientStream, s *Session, db int) error {
	if err := s.ensureOpen(); err != nil {
		return err
	}
	opts := *s.client.Options()
	opts.DB = db
	opts.PoolSize = 1
	opts.MinIdleConns = 0
	conn := redisclient.NewClient(&opts)
	defer func() { _ = conn.Close() }()
	table := s.commands.get(client.Context(), s.client)
	return runConsole(client, fmt.Sprintf(consoleBanner, db), redisPrompt(db), consoleHandler{
		complete: table.completeLine,
		run: func(line string, ask asker) string {
			return consoleLine(client.Context(), rc, s, conn, table, line, ask)
		},
	})
}

func consoleLine(ctx context.Context, rc *plugin.RequestContext, s *Session, conn *redisclient.Client, table *commandTable, line string, ask asker) string {
	args, _ := parseCommand(line)
	if len(args) > 0 {
		switch strings.ToUpper(args[0]) {
		case "HELP":
			return table.help(args[1:]) + "\n"
		case "CLEAR":
			return "\x1b[2J\x1b[H"
		}
	}
	confirmed := false
	out, err := runCommand(ctx, s, conn, table, line, false)
	var held confirmationError
	if errors.As(err, &held) {
		rc.Audit(plugin.AuditDenied, commandAudit(line, out, err, false), err)
		if !ask(held) {
			return dim("Cancelled.") + "\n"
		}
		confirmed = true
		out, err = runCommand(ctx, s, conn, table, line, true)
	}
	rc.Audit(commandAuditResult(err), commandAudit(line, out, err, confirmed), err)
	if err != nil {
		return consoleError(table, args, err) + "\n"
	}
	return formatReply(out.value, out.status) + "\n"
}

// consoleError prints a failure like redis-cli, adding the command's syntax
// when the server rejected its arguments.
func consoleError(table *commandTable, args []string, err error) string {
	text, ok := renderReplyError(err)
	if !ok {
		text = ansiRed + "(error) " + plugin.UserMessage(err) + ansiReset
	}
	if strings.Contains(err.Error(), "wrong number of arguments") || strings.Contains(err.Error(), "syntax error") {
		if spec := table.lookup(args); spec != nil && spec.syntax != "" {
			text += "\n" + dim("Usage: "+spec.usage())
		}
	}
	return text
}

func commandAuditResult(err error) plugin.AuditResult {
	var held confirmationError
	switch {
	case err == nil, errors.Is(err, redisclient.Nil):
		return plugin.AuditAllowed
	case errors.As(err, &held), errors.Is(err, plugin.ErrForbidden):
		return plugin.AuditDenied
	}
	return plugin.AuditError
}

func commandAudit(line string, out commandOutcome, err error, confirmed bool) map[string]string {
	params := map[string]string{"command": out.name, "hash": sqldb.QueryHash(line)}
	if out.elapsed > 0 {
		params["elapsedMs"] = strconv.FormatInt(out.elapsed.Milliseconds(), 10)
	}
	if confirmed {
		params["confirmed"] = "true"
	}
	if err != nil && !errors.Is(err, redisclient.Nil) {
		params["error"] = err.Error()
	}
	return params
}
