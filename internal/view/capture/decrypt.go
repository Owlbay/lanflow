package capture

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"lanflow/internal/app"
	"lanflow/internal/i18n"
	"lanflow/internal/model"
	"lanflow/internal/view/env"
)

// The HTTPS 解密 switch. Turning it on starts a process and reloads the
// core, which takes seconds and cannot be called off: until it is done the
// switch rests in the middle and takes no taps (specs/ui-redesign §8.1).

// turning is the decryption on its way on or off, and why the last way
// failed. UI thread only.
type turning struct {
	state env.SwitchState // SwitchTurningOn or SwitchTurningOff, 0 when settled
	from  int64           // the row whose detail was open as it began, 0 for none
	err   string
	again func()              // what trying again does, where it may do with nothing else changed; else nil
	at    model.CaptureStatus // as err left it
}

func (t *turning) busy() bool { return t.state != env.SwitchOff }

// settle forgets a failure that no longer holds: the decryption was turned on
// or off since, as from the tray, or what it may have been for is dealt with,
// the root certificate being trusted now or the selection another. An
// installation called off leaves the root untrusted, and the reason stands.
// What matters is the state the failure left, not the one asked for: turning
// off can fail with the decryption off already, the core having refused the
// configuration without it.
func (t *turning) settle(st model.CaptureStatus) {
	if t.err == "" {
		return
	}
	now, then := st.Settings, t.at.Settings
	if st.Enabled != t.at.Enabled ||
		st.CA == model.CATrusted && t.at.CA != model.CATrusted ||
		now.Acknowledged != then.Acknowledged || !sameSelection(now, then) {
		t.err = ""
	}
}

// switchDecryption has job, off the UI thread, turn the decryption on or
// off, the switch in the middle meanwhile.
func (p *Page) switchDecryption(on bool, job func() error) {
	if p.turn.busy() {
		return
	}
	p.e.FlushUndo() // it starts or drops the records
	p.turn = turning{from: p.sel}
	again := func() { p.switchDecryption(on, job) } // without what is said of this time
	p.e.WithKey(env.KeyWork{Name: "capture", Do: job, Busy: func(busy bool) {
		switch {
		case !busy:
			p.turn.state = env.SwitchOff
		case on:
			p.turn.state = env.SwitchTurningOn
		default:
			p.turn.state = env.SwitchTurningOff
		}
	}, Refused: func(err error, _ func()) {
		p.turn.err, p.turn.at, p.turn.again = p.e.RefusedText(err), p.e.API.CaptureStatus(), again
	}, Done: func(err error) {
		if err != nil {
			p.turn.err, p.turn.at = err.Error(), p.e.API.CaptureStatus()
			if on && errors.Is(err, app.ErrCaptureKeyLocked) { // the keychain asks again
				p.turn.again = again
			}
		}
	}})
}

// switchPad is over and under what a row of the switch's card says.
const switchPad = 10

// decryptSwitch is the card with the switch: what is decrypted, or why it
// could not be turned on, and the time it turns itself off.
func (p *Page) decryptSwitch(c *ui.Context, st model.CaptureStatus) {
	k, z := env.Tokens(c), env.Sizes(c)
	title := i18n.T("HTTPS 解密")
	row := func(content func()) {
		ui.Row(c).Gap(12).MinHeight(z.SettingRow).Padding(switchPad, z.CardPad, switchPad, z.CardPadWide).AlignItems(ui.Center).Children(content)
	}
	env.Card(c.Key("decrypt")).Shrink(0).Clip().Dividers(1, k.Hair).Children(func() {
		row(func() {
			ui.Column(c).Gap(2).Grow(1).Basis(0).MinWidth(0).Children(func() {
				env.Text(c, env.TextBodyStrong, title)
				switch {
				case p.turn.err != "":
					env.ErrorText(c, p.turn.err).Selectable()
				default:
					if note := p.decryptNote(st); note != "" {
						env.Num(c, env.TextCaption, note).TextColor(k.Muted)
					}
				}
			})
			if p.turn.err != "" && p.turn.again != nil {
				env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("重试"), OnClick: p.turn.again}).Shrink(0)
			}
			state := p.turn.state
			if !p.turn.busy() {
				state = env.SwitchOf(st.Enabled)
			}
			sw := env.Switch(c, env.SwitchRow, state, title, func() { p.tapSwitch(st) }).Shrink(0)
			switch state {
			case env.SwitchTurningOn, env.SwitchTurningOff:
				sw.Value(p.decryptNote(st))
			}
		})
		if st.Enabled && !p.turn.busy() && !st.Until.IsZero() {
			row(func() {
				env.Num(c, env.TextBody, i18n.Tf("%s 后自动关闭", Remaining(st.Until))).Grow(1).Basis(0).MinWidth(0)
				env.Button(c, env.Btn{Kind: env.Secondary, OnCard: true, Label: i18n.T("延长 30 分钟"), OnClick: func() {
					p.e.Try(i18n.T("自动关闭时间没有延长"), p.e.API.ExtendCapture, nil)
				}}).Shrink(0)
			})
		}
	})
}

// decryptNote is the line under the switch's name.
func (p *Page) decryptNote(st model.CaptureStatus) string {
	switch p.turn.state {
	case env.SwitchTurningOn:
		return i18n.T("正在开启…")
	case env.SwitchTurningOff:
		return i18n.T("正在关闭…")
	}
	if st.Settings.NoRecord {
		return i18n.T("暂停期间的请求不会解密，也不会保存")
	}
	if !st.Enabled {
		return i18n.T("只记录主机和大小")
	}
	return strings.Join(selection(st), " · ")
}

// selection counts what is chosen for decryption.
func selection(st model.CaptureStatus) []string {
	var parts []string
	if st.Domains > 0 {
		parts = append(parts, i18n.Tn(st.Domains, "%d 个主机", st.Domains))
	}
	if st.Apps > 0 {
		parts = append(parts, i18n.Tn(st.Apps, "%d 个程序", st.Apps))
	}
	return parts
}

// tapSwitch turns the decryption on or off. Before the first time the
// explanation has to be read, so it opens instead.
func (p *Page) tapSwitch(st model.CaptureStatus) {
	switch {
	case p.turn.busy():
	case !st.Enabled && !st.Settings.Acknowledged:
		p.edit(st.Settings)
	default:
		on := !st.Enabled
		p.switchDecryption(on, func() error { return p.e.API.SetCapture(on) })
	}
}

// Remaining formats the time left before the automatic turn-off.
func Remaining(until time.Time) string {
	if until.IsZero() {
		return ""
	}
	d := time.Until(until)
	if d < 0 {
		d = 0
	}
	// Count whole seconds up, so a fresh 30-minute window reads 30:00
	// whether or not the clock has ticked since it was set (Windows' clock
	// is coarse).
	d = (d + time.Second - 1).Truncate(time.Second)
	return fmt.Sprintf("%02d:%02d", int(d.Minutes()), int(d.Seconds())%60)
}
