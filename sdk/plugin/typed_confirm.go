package plugin

// NeedsTypedConfirm reports whether the renderer makes the user type the
// target before running a with the given request input. Critical actions
// (always, or because the input matches CriticalWhen) always do; privileged
// ones do unless they only open a panel, download a file or type text into a
// visible terminal. The frontend applies the same rule (shared case table in
// testdata/typed_confirm_cases.json).
func NeedsTypedConfirm(a ProjectedAction, input map[string]any) bool {
	if a.Critical || (a.CriticalWhen != nil && a.CriticalWhen.Matches(input)) {
		return true
	}
	if a.Risk != RiskPrivileged {
		return false
	}
	opensPanel := a.Panel != "" && (a.Open == OpenDock || a.Open == OpenDialog)
	return !opensPanel && a.Open != OpenURL && !typesIntoTerminal(a)
}

func typesIntoTerminal(a ProjectedAction) bool {
	if a.OnSuccess == nil {
		return false
	}
	for _, e := range a.OnSuccess.Effects {
		if e.Type == ActionEffectTerminalInput {
			return true
		}
	}
	return false
}
