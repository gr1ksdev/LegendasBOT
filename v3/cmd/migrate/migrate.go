package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// ── Relatório ──

type tableReport struct {
	source   int
	migrated int
	skipped  int
	errCount int
	errs     []string
	keys     []string
}

func (t *tableReport) fail(err error) {
	t.errCount++
	if len(t.errs) < 5 {
		t.errs = append(t.errs, err.Error())
	}
}

func (t *tableReport) key(k string) { t.keys = append(t.keys, k) }

type summary struct {
	migrated int
	errors   int
}

type report struct {
	tables map[string]*tableReport
	order  []string
	notes  []string
}

func newReport() *report {
	return &report{tables: map[string]*tableReport{}}
}

func (r *report) table(name string) *tableReport {
	if t, ok := r.tables[name]; ok {
		return t
	}
	t := &tableReport{}
	r.tables[name] = t
	r.order = append(r.order, name)
	return t
}

func (r *report) note(msg string) { r.notes = append(r.notes, msg) }

func (r *report) addStepError(step string, err error) { r.table(step).fail(err) }

func (r *report) print(w io.Writer) summary {
	fmt.Fprintf(w, "\n%-26s %7s %9s %10s %6s %-16s\n", "TABELA", "ORIGEM", "MIGRADOS", "IGNORADOS", "ERROS", "CHECKSUM")

	var s summary
	for _, name := range r.order {
		t := r.tables[name]
		checksum := ""
		if len(t.keys) > 0 {
			sort.Strings(t.keys)
			h := sha256.Sum256([]byte(strings.Join(t.keys, "\n")))
			checksum = hex.EncodeToString(h[:])[:16]
		}
		fmt.Fprintf(w, "%-26s %7d %9d %10d %6d %-16s\n", name, t.source, t.migrated, t.skipped, t.errCount, checksum)
		s.migrated += t.migrated
		s.errors += t.errCount
	}

	fmt.Fprintf(w, "\nTotal migrado: %d | erros: %d\n", s.migrated, s.errors)
	if len(r.notes) > 0 {
		fmt.Fprintln(w, "\nObservações:")
		for _, n := range r.notes {
			fmt.Fprintln(w, " -", n)
		}
	}
	return s
}

// ── Migrador ──

type migrator struct {
	ctx     context.Context
	src     *sql.DB
	tx      *sql.Tx
	rep     *report
	verbose bool

	defaultCaptions map[int64]string
}

func newMigrator(ctx context.Context, src, dst *sql.DB, rep *report, verbose bool) (*migrator, error) {
	tx, err := dst.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("iniciar transação: %w", err)
	}
	return &migrator{
		ctx:             ctx,
		src:             src,
		tx:              tx,
		rep:             rep,
		verbose:         verbose,
		defaultCaptions: map[int64]string{},
	}, nil
}

func (m *migrator) commit() error   { return m.tx.Commit() }
func (m *migrator) rollback() error { return m.tx.Rollback() }

// execRow executa um statement protegido por SAVEPOINT: em caso de erro a
// transação volta ao ponto seguro e continua, em vez de abortar tudo.
func (m *migrator) execRow(query string, args ...any) error {
	if _, err := m.tx.ExecContext(m.ctx, "SAVEPOINT row_sp"); err != nil {
		return err
	}
	if _, err := m.tx.ExecContext(m.ctx, query, args...); err != nil {
		_, _ = m.tx.ExecContext(m.ctx, "ROLLBACK TO SAVEPOINT row_sp")
		_, _ = m.tx.ExecContext(m.ctx, "RELEASE SAVEPOINT row_sp")
		return err
	}
	_, err := m.tx.ExecContext(m.ctx, "RELEASE SAVEPOINT row_sp")
	return err
}

func (m *migrator) exec(query string, args ...any) error {
	_, err := m.tx.ExecContext(m.ctx, query, args...)
	return err
}

func (m *migrator) query(query string, fn func(map[string]any) error) error {
	rows, err := m.src.QueryContext(m.ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return err
	}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		row := make(map[string]any, len(cols))
		for i, c := range cols {
			row[c] = vals[i]
		}
		if err := fn(row); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (m *migrator) logf(format string, args ...any) {
	if m.verbose {
		fmt.Printf(format+"\n", args...)
	}
}

func missingTable(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "no such table") || strings.Contains(msg, "42P01")
}

type step struct {
	name string
	fn   func(*migrator) error
}

func allSteps() []step {
	return []step{
		{"users", migrateUsers},
		{"channels", migrateChannels},
		{"channel_settings", migrateChannelSettings},
		{"separators", migrateSeparators},
		{"captions", migrateCaptions},
		{"caption_permissions", migrateCaptionPermissions},
		{"caption_buttons", migrateCaptionButtons},
		{"custom_captions", migrateCustomCaptions},
		{"custom_caption_buttons", migrateCustomCaptionButtons},
		{"server_settings", migrateServerSettings},
		{"premium_features", migratePremiumFeatures},
		{"subscriptions", migrateSubscriptions},
		{"post_templates", migratePostTemplates},
		{"scheduled_posts", migrateScheduledPosts},
	}
}

// ── Etapas ──

func migrateUsers(m *migrator) error {
	tr := m.rep.table("users")
	extraChannels := 0

	err := m.query(`SELECT user_id, first_name, username, is_admin, is_blacklisted, is_contribute,
			features, created_at, updated_at FROM users`, func(row map[string]any) error {
		tr.source++
		id := i64(row["user_id"])
		created := timeOrNow(timeVal(row["created_at"]))
		updated := timeOrNow(timeVal(row["updated_at"]))

		err := m.execRow(`INSERT INTO users (user_id, first_name, username, is_admin, is_blacklisted, is_contributor, created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
ON CONFLICT (user_id) DO UPDATE SET first_name=EXCLUDED.first_name, username=EXCLUDED.username,
	is_admin=EXCLUDED.is_admin, is_blacklisted=EXCLUDED.is_blacklisted, is_contributor=EXCLUDED.is_contributor,
	updated_at=EXCLUDED.updated_at`,
			id, str(row["first_name"]), nullableString(str(row["username"])),
			boolVal(row["is_admin"]), boolVal(row["is_blacklisted"]), boolVal(row["is_contribute"]),
			created, updated)
		if err != nil {
			tr.fail(err)
			return nil
		}
		tr.migrated++
		tr.key(fmt.Sprintf("user:%d", id))

		var feats map[string]any
		if raw := str(row["features"]); raw != "" && json.Unmarshal([]byte(raw), &feats) == nil {
			for jsonKey, featureKey := range map[string]string{
				"managedPremiumAccount": "managed_premium_account",
				"customEmojis":          "custom_emojis",
			} {
				if v, ok := feats[jsonKey].(bool); ok && v {
					if err := m.execRow(`INSERT INTO user_features (user_id, feature_key, enabled, granted_at)
VALUES ($1,$2,TRUE,$3) ON CONFLICT (user_id, feature_key) DO UPDATE SET enabled=TRUE`, id, featureKey, created); err != nil {
						tr.fail(err)
					}
				}
			}
			if n, ok := feats["extraChannels"].(float64); ok && n > 0 {
				extraChannels++
			}
		}
		return nil
	})
	if extraChannels > 0 {
		m.rep.note(fmt.Sprintf("%d usuário(s) com extraChannels no JSON de features: não migrado (v3 não tem campo equivalente em subscriptions)", extraChannels))
	}
	return err
}

func migrateChannels(m *migrator) error {
	tr := m.rep.table("channels")
	return m.query(`SELECT id, title, invite_url, owner_id, token_version, created_at, updated_at FROM channels`, func(row map[string]any) error {
		tr.source++
		id := i64(row["id"])
		err := m.execRow(`INSERT INTO channels (id, title, invite_url, owner_id, token_version, created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7)
ON CONFLICT (id) DO UPDATE SET title=EXCLUDED.title, invite_url=EXCLUDED.invite_url,
	owner_id=EXCLUDED.owner_id, token_version=EXCLUDED.token_version, updated_at=EXCLUDED.updated_at`,
			id, str(row["title"]), nullableString(str(row["invite_url"])), i64(row["owner_id"]),
			i64(row["token_version"]), timeOrNow(timeVal(row["created_at"])), timeOrNow(timeVal(row["updated_at"])))
		if err != nil {
			tr.fail(err)
			return nil
		}
		tr.migrated++
		tr.key(fmt.Sprintf("channel:%d", id))
		return nil
	})
}

func migrateChannelSettings(m *migrator) error {
	tr := m.rep.table("channel_settings")

	err := m.query(`SELECT id, new_pack_caption, new_pack_message_buttons, new_pack_sticker_buttons,
			new_pack_message_position, new_pack_reply_to_sticker, reaction_position, dynamic_links,
			dl_bot_buttons, dl_bot_captions, dl_bot_reactions, native_reactions_enabled,
			native_reactions, native_reaction_mode, reactions, updated_at FROM channels`, func(row map[string]any) error {
		tr.source++
		channelID := i64(row["id"])
		err := m.execRow(`INSERT INTO channel_settings (channel_id, new_pack_caption, new_pack_buttons,
	new_pack_sticker_buttons, new_pack_position, new_pack_reply_sticker, reaction_position, dynamic_links,
	dl_bot_buttons, dl_bot_captions, dl_bot_reactions, native_reactions_enabled, native_reactions,
	native_reaction_mode, bot_reactions, bot_reactions_position, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13::jsonb,$14,$15::jsonb,$16,$17)
ON CONFLICT (channel_id) DO UPDATE SET new_pack_caption=EXCLUDED.new_pack_caption,
	new_pack_buttons=EXCLUDED.new_pack_buttons, new_pack_sticker_buttons=EXCLUDED.new_pack_sticker_buttons,
	new_pack_position=EXCLUDED.new_pack_position, new_pack_reply_sticker=EXCLUDED.new_pack_reply_sticker,
	reaction_position=EXCLUDED.reaction_position, dynamic_links=EXCLUDED.dynamic_links,
	dl_bot_buttons=EXCLUDED.dl_bot_buttons, dl_bot_captions=EXCLUDED.dl_bot_captions,
	dl_bot_reactions=EXCLUDED.dl_bot_reactions, native_reactions_enabled=EXCLUDED.native_reactions_enabled,
	native_reactions=EXCLUDED.native_reactions, native_reaction_mode=EXCLUDED.native_reaction_mode,
	bot_reactions=EXCLUDED.bot_reactions, bot_reactions_position=EXCLUDED.bot_reactions_position,
	updated_at=EXCLUDED.updated_at`,
			channelID, nullableString(str(row["new_pack_caption"])),
			boolVal(row["new_pack_message_buttons"]), boolVal(row["new_pack_sticker_buttons"]),
			str(row["new_pack_message_position"]), boolVal(row["new_pack_reply_to_sticker"]),
			i64(row["reaction_position"]), boolVal(row["dynamic_links"]),
			boolVal(row["dl_bot_buttons"]), boolVal(row["dl_bot_captions"]), boolVal(row["dl_bot_reactions"]),
			boolVal(row["native_reactions_enabled"]), jsonOrEmptyArray(str(row["native_reactions"])),
			str(row["native_reaction_mode"]), splitReactionsJSON(str(row["reactions"])), i64(row["reaction_position"]),
			timeOrNow(timeVal(row["updated_at"])))
		if err != nil {
			tr.fail(err)
			return nil
		}
		tr.migrated++
		tr.key(fmt.Sprintf("settings:%d", channelID))
		return nil
	})
	return err
}

// splitReactionsJSON converte a lista separada por vírgula da v2 em JSON.
func splitReactionsJSON(raw string) string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func migrateSeparators(m *migrator) error {
	tr := m.rep.table("separators")
	return m.query(`SELECT owner_channel_id, type, separator_id, separator_url, emoji_text, emoji_id,
			emoji_entities_json, created_at, updated_at FROM separators`, func(row map[string]any) error {
		tr.source++
		channelID := i64(row["owner_channel_id"])
		err := m.execRow(`INSERT INTO separators (channel_id, type, sticker_file_id, sticker_url, emoji_text,
	emoji_id, emoji_entities, created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8,$9)
ON CONFLICT (channel_id) DO UPDATE SET type=EXCLUDED.type, sticker_file_id=EXCLUDED.sticker_file_id,
	sticker_url=EXCLUDED.sticker_url, emoji_text=EXCLUDED.emoji_text, emoji_id=EXCLUDED.emoji_id,
	emoji_entities=EXCLUDED.emoji_entities, updated_at=EXCLUDED.updated_at`,
			channelID, str(row["type"]), nullableString(str(row["separator_id"])),
			nullableString(str(row["separator_url"])), nullableString(str(row["emoji_text"])),
			nullableString(str(row["emoji_id"])), jsonOrNull(str(row["emoji_entities_json"])),
			timeOrNow(timeVal(row["created_at"])), timeOrNow(timeVal(row["updated_at"])))
		if err != nil {
			tr.fail(err)
			return nil
		}
		tr.migrated++
		tr.key(fmt.Sprintf("separator:%d", channelID))
		return nil
	})
}

func migrateCaptions(m *migrator) error {
	tr := m.rep.table("captions")
	return m.query(`SELECT caption_id, caption, entities, use_entities, owner_channel_id, created_at, updated_at
			FROM default_captions`, func(row map[string]any) error {
		tr.source++
		channelID := i64(row["owner_channel_id"])
		id := mapUUID(str(row["caption_id"]))
		m.defaultCaptions[channelID] = id

		err := m.execRow(`INSERT INTO captions (id, channel_id, kind, text, entities, use_entities, link_preview, created_at, updated_at)
VALUES ($1,$2,'default',$3,$4::jsonb,$5,TRUE,$6,$7)
ON CONFLICT (id) DO UPDATE SET channel_id=EXCLUDED.channel_id, text=EXCLUDED.text,
	entities=EXCLUDED.entities, use_entities=EXCLUDED.use_entities, updated_at=EXCLUDED.updated_at`,
			id, channelID, str(row["caption"]), jsonOrNull(str(row["entities"])),
			boolVal(row["use_entities"]), timeOrNow(timeVal(row["created_at"])), timeOrNow(timeVal(row["updated_at"])))
		if err != nil {
			tr.fail(err)
			return nil
		}
		tr.migrated++
		tr.key("caption:" + id)
		return nil
	})
}

func migrateCaptionPermissions(m *migrator) error {
	tr := m.rep.table("caption_permissions")
	msgErr := m.query(`SELECT owner_caption_id, link_preview, message, audio, video, photo, document,
			sticker, gif, reactions FROM message_permissions`, func(row map[string]any) error {
		tr.source++
		captionID := mapUUID(str(row["owner_caption_id"]))
		err := m.execRow(`INSERT INTO message_permissions (caption_id, link_preview, message, audio, video, photo,
	document, sticker, gif, reactions)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
ON CONFLICT (caption_id) DO UPDATE SET link_preview=EXCLUDED.link_preview, message=EXCLUDED.message,
	audio=EXCLUDED.audio, video=EXCLUDED.video, photo=EXCLUDED.photo, document=EXCLUDED.document,
	sticker=EXCLUDED.sticker, gif=EXCLUDED.gif, reactions=EXCLUDED.reactions`,
			captionID, boolVal(row["link_preview"]), boolVal(row["message"]), boolVal(row["audio"]),
			boolVal(row["video"]), boolVal(row["photo"]), boolVal(row["document"]),
			boolVal(row["sticker"]), boolVal(row["gif"]), boolVal(row["reactions"]))
		if err != nil {
			tr.fail(err)
			return nil
		}
		tr.migrated++
		tr.key("msgperm:" + captionID)
		return nil
	})
	if msgErr != nil && !missingTable(msgErr) {
		return msgErr
	}

	btnErr := m.query(`SELECT owner_caption_id, message, audio, video, photo, document, sticker, gif
			FROM buttons_permissions`, func(row map[string]any) error {
		tr.source++
		captionID := mapUUID(str(row["owner_caption_id"]))
		err := m.execRow(`INSERT INTO button_permissions (caption_id, message, audio, video, photo, document, sticker, gif)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
ON CONFLICT (caption_id) DO UPDATE SET message=EXCLUDED.message, audio=EXCLUDED.audio, video=EXCLUDED.video,
	photo=EXCLUDED.photo, document=EXCLUDED.document, sticker=EXCLUDED.sticker, gif=EXCLUDED.gif`,
			captionID, boolVal(row["message"]), boolVal(row["audio"]), boolVal(row["video"]),
			boolVal(row["photo"]), boolVal(row["document"]), boolVal(row["sticker"]), boolVal(row["gif"]))
		if err != nil {
			tr.fail(err)
			return nil
		}
		tr.migrated++
		tr.key("btnperm:" + captionID)
		return nil
	})
	if btnErr != nil && !missingTable(btnErr) {
		return btnErr
	}
	return nil
}

func migrateCaptionButtons(m *migrator) error {
	tr := m.rep.table("caption_buttons")
	orphans := 0
	err := m.query(`SELECT button_id, name_button, button_url, style, position_x, position_y, owner_channel_id
			FROM buttons`, func(row map[string]any) error {
		tr.source++
		captionID, ok := m.defaultCaptions[i64(row["owner_channel_id"])]
		if !ok {
			tr.skipped++
			orphans++
			return nil
		}
		err := m.execRow(`INSERT INTO caption_buttons (id, caption_id, label, url, style, row, col)
VALUES ($1,$2,$3,$4,$5,$6,$7)
ON CONFLICT (id) DO UPDATE SET caption_id=EXCLUDED.caption_id, label=EXCLUDED.label, url=EXCLUDED.url,
	style=EXCLUDED.style, row=EXCLUDED.row, col=EXCLUDED.col`,
			mapUUID(str(row["button_id"])), captionID, str(row["name_button"]), str(row["button_url"]),
			nullableString(str(row["style"])), i64(row["position_x"]), i64(row["position_y"]))
		if err != nil {
			tr.fail(err)
			return nil
		}
		tr.migrated++
		tr.key("btn:" + str(row["button_id"]))
		return nil
	})
	if orphans > 0 {
		m.rep.note(fmt.Sprintf("%d botão(ões) sem legenda default no canal: ignorados", orphans))
	}
	return err
}

func migrateCustomCaptions(m *migrator) error {
	tr := m.rep.table("custom_captions")
	return m.query(`SELECT caption_id, code, caption, link_preview, owner_channel_id, created_at, updated_at
			FROM custom_captions`, func(row map[string]any) error {
		tr.source++
		id := mapUUID(str(row["caption_id"]))
		err := m.execRow(`INSERT INTO captions (id, channel_id, kind, code, text, link_preview, created_at, updated_at)
VALUES ($1,$2,'custom',$3,$4,$5,$6,$7)
ON CONFLICT (id) DO UPDATE SET channel_id=EXCLUDED.channel_id, code=EXCLUDED.code, text=EXCLUDED.text,
	link_preview=EXCLUDED.link_preview, updated_at=EXCLUDED.updated_at`,
			id, i64(row["owner_channel_id"]), str(row["code"]), str(row["caption"]),
			boolVal(row["link_preview"]), timeOrNow(timeVal(row["created_at"])), timeOrNow(timeVal(row["updated_at"])))
		if err != nil {
			tr.fail(err)
			return nil
		}
		tr.migrated++
		tr.key("customcaption:" + id)
		return nil
	})
}

func migrateCustomCaptionButtons(m *migrator) error {
	tr := m.rep.table("custom_caption_buttons")
	return m.query(`SELECT button_id, name_button, button_url, style, position_x, position_y, owner_caption_id
			FROM custom_caption_buttons`, func(row map[string]any) error {
		tr.source++
		err := m.execRow(`INSERT INTO caption_buttons (id, caption_id, label, url, style, row, col)
VALUES ($1,$2,$3,$4,$5,$6,$7)
ON CONFLICT (id) DO UPDATE SET caption_id=EXCLUDED.caption_id, label=EXCLUDED.label, url=EXCLUDED.url,
	style=EXCLUDED.style, row=EXCLUDED.row, col=EXCLUDED.col`,
			mapUUID(str(row["button_id"])), mapUUID(str(row["owner_caption_id"])),
			str(row["name_button"]), str(row["button_url"]), nullableString(str(row["style"])),
			i64(row["position_x"]), i64(row["position_y"]))
		if err != nil {
			tr.fail(err)
			return nil
		}
		tr.migrated++
		tr.key("cbtn:" + str(row["button_id"]))
		return nil
	})
}

func migrateServerSettings(m *migrator) error {
	tr := m.rep.table("server_settings")
	found := false
	err := m.query(`SELECT id, maintence, force_join, global_default_caption, global_new_pack_caption,
			fixed_post_builder_enabled, fixed_post_builder_key, fixed_post_builder_payload,
			log_retention_days, logs_enabled FROM server_configs ORDER BY id LIMIT 1`, func(row map[string]any) error {
		found = true
		tr.source++
		settings := map[string]any{
			"maintenance":              boolVal(row["maintence"]),
			"force_join":               boolVal(row["force_join"]),
			"captions.global_default":  str(row["global_default_caption"]),
			"captions.global_new_pack": str(row["global_new_pack_caption"]),
			"postbuilder.fixed": map[string]any{
				"enabled": boolVal(row["fixed_post_builder_enabled"]),
				"key":     str(row["fixed_post_builder_key"]),
				"payload": json.RawMessage(jsonStringOrValue(str(row["fixed_post_builder_payload"]))),
			},
			"logs.retention_days": i64(row["log_retention_days"]),
			"logs.enabled":        boolVal(row["logs_enabled"]),
		}
		for key, value := range settings {
			raw, err := json.Marshal(value)
			if err != nil {
				tr.fail(err)
				continue
			}
			if err := m.execRow(`INSERT INTO server_settings (key, value, updated_at) VALUES ($1,$2::jsonb,now())
ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=now()`, key, string(raw)); err != nil {
				tr.fail(err)
				continue
			}
			tr.migrated++
			tr.key("setting:" + key)
		}
		return nil
	})
	if !found && err == nil {
		m.rep.note("server_configs vazio: nenhuma configuração global migrada")
	}
	return err
}

func migratePremiumFeatures(m *migrator) error {
	tr := m.rep.table("premium_features")
	return m.query(`SELECT key, name, description, enabled, price, updated_at FROM premium_features`, func(row map[string]any) error {
		tr.source++
		key := str(row["key"])
		err := m.execRow(`INSERT INTO premium_features (key, name, description, enabled, price, updated_at)
VALUES ($1,$2,$3,$4,$5,$6)
ON CONFLICT (key) DO UPDATE SET name=EXCLUDED.name, description=EXCLUDED.description,
	enabled=EXCLUDED.enabled, price=EXCLUDED.price, updated_at=EXCLUDED.updated_at`,
			key, str(row["name"]), str(row["description"]), boolVal(row["enabled"]),
			i64(row["price"]), timeOrNow(timeVal(row["updated_at"])))
		if err != nil {
			tr.fail(err)
			return nil
		}
		tr.migrated++
		tr.key("feature:" + key)
		return nil
	})
}

func migrateSubscriptions(m *migrator) error {
	tr := m.rep.table("subscriptions")

	type sub struct {
		id      string
		userID  int64
		status  string
		start   time.Time
		end     time.Time
		cancel  bool
		created time.Time
		updated time.Time
		extras  int64
	}

	var subs []sub
	err := m.query(`SELECT id, user_id, status, current_period_start, current_period_end,
			extra_channels, cancel_at_period_end, created_at, updated_at FROM subscriptions`, func(row map[string]any) error {
		tr.source++
		subs = append(subs, sub{
			id:      str(row["id"]),
			userID:  i64(row["user_id"]),
			status:  str(row["status"]),
			start:   timeVal(row["current_period_start"]),
			end:     timeVal(row["current_period_end"]),
			extras:  i64(row["extra_channels"]),
			cancel:  boolVal(row["cancel_at_period_end"]),
			created: timeVal(row["created_at"]),
			updated: timeVal(row["updated_at"]),
		})
		return nil
	})
	if err != nil {
		return err
	}

	// v3 tem UNIQUE(user_id): mantém a assinatura com período mais recente.
	latest := map[int64]sub{}
	for _, s := range subs {
		prev, ok := latest[s.userID]
		if !ok || s.end.After(prev.end) {
			latest[s.userID] = s
		}
	}

	extraNote := 0
	for _, s := range subs {
		if latest[s.userID].id != s.id {
			tr.skipped++
			continue
		}
		if s.extras > 0 {
			extraNote++
		}
		err := m.execRow(`INSERT INTO subscriptions (id, user_id, plan, status, started_at, expires_at, auto_renew, created_at, updated_at)
VALUES ($1,$2,'premium_base',$3,$4,$5,$6,$7,$8)
ON CONFLICT (user_id) DO UPDATE SET plan=EXCLUDED.plan, status=EXCLUDED.status,
	started_at=EXCLUDED.started_at, expires_at=EXCLUDED.expires_at, auto_renew=EXCLUDED.auto_renew,
	updated_at=EXCLUDED.updated_at`,
			mapUUID(s.id), s.userID, s.status, nullableTime(s.start), nullableTime(s.end),
			!s.cancel, timeOrNow(s.created), timeOrNow(s.updated))
		if err != nil {
			tr.fail(err)
			continue
		}
		tr.migrated++
		tr.key(fmt.Sprintf("sub:%d", s.userID))
	}
	if extraNote > 0 {
		m.rep.note(fmt.Sprintf("%d assinatura(s) com canais extras: contagem não migrada (v3 não tem campo equivalente)", extraNote))
	}
	return nil
}

func migratePostTemplates(m *migrator) error {
	tr := m.rep.table("post_templates")
	return m.query(`SELECT id, owner_id, name, template_data, created_at, updated_at FROM user_post_templates`, func(row map[string]any) error {
		tr.source++
		id := mapUUID(str(row["id"]))
		err := m.execRow(`INSERT INTO post_templates (id, user_id, name, payload, created_at, updated_at)
VALUES ($1,$2,$3,$4::jsonb,$5,$6)
ON CONFLICT (id) DO UPDATE SET user_id=EXCLUDED.user_id, name=EXCLUDED.name,
	payload=EXCLUDED.payload, updated_at=EXCLUDED.updated_at`,
			id, i64(row["owner_id"]), str(row["name"]), jsonStringOrValue(str(row["template_data"])),
			timeOrNow(timeVal(row["created_at"])), timeOrNow(timeVal(row["updated_at"])))
		if err != nil {
			tr.fail(err)
			return nil
		}
		tr.migrated++
		tr.key("posttemplate:" + id)
		return nil
	})
}

func migrateScheduledPosts(m *migrator) error {
	tr := m.rep.table("scheduled_posts")
	return m.query(`SELECT id, owner_id, channel_id, post_data, schedule_type, scheduled_at, next_run_at,
			repeat_until, interval_min, window_start, window_end, queue_group_id, queue_position, loop_queue,
			pin_message, auto_delete_min, status, processing_at, last_error, schedule_days, created_at, updated_at
			FROM scheduled_posts`, func(row map[string]any) error {
		tr.source++
		id := mapUUID(str(row["id"]))
		err := m.execRow(`INSERT INTO scheduled_posts (id, channel_id, owner_id, payload, schedule_type,
	scheduled_at, next_run_at, repeat_days, repeat_until, queue_group_id, queue_position, loop_queue,
	pin_message, auto_delete_min, interval_min, window_start, window_end, status, claimed_at, last_error,
	created_at, updated_at)
VALUES ($1,$2,$3,$4::jsonb,$5,$6,$7,$8::jsonb,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22)
ON CONFLICT (id) DO UPDATE SET channel_id=EXCLUDED.channel_id, owner_id=EXCLUDED.owner_id,
	payload=EXCLUDED.payload, schedule_type=EXCLUDED.schedule_type, scheduled_at=EXCLUDED.scheduled_at,
	next_run_at=EXCLUDED.next_run_at, repeat_days=EXCLUDED.repeat_days, repeat_until=EXCLUDED.repeat_until,
	queue_group_id=EXCLUDED.queue_group_id, queue_position=EXCLUDED.queue_position,
	loop_queue=EXCLUDED.loop_queue, pin_message=EXCLUDED.pin_message, auto_delete_min=EXCLUDED.auto_delete_min,
	interval_min=EXCLUDED.interval_min, window_start=EXCLUDED.window_start, window_end=EXCLUDED.window_end,
	status=EXCLUDED.status, claimed_at=EXCLUDED.claimed_at, last_error=EXCLUDED.last_error,
	updated_at=EXCLUDED.updated_at`,
			id, i64(row["channel_id"]), i64(row["owner_id"]), jsonStringOrValue(str(row["post_data"])),
			str(row["schedule_type"]), nullableTime(timeVal(row["scheduled_at"])),
			nullableTime(timeVal(row["next_run_at"])), jsonOrNull(str(row["schedule_days"])),
			nullableTime(timeVal(row["repeat_until"])), mapUUIDOrNull(str(row["queue_group_id"])),
			i64(row["queue_position"]), boolVal(row["loop_queue"]), boolVal(row["pin_message"]),
			i64(row["auto_delete_min"]), i64(row["interval_min"]), str(row["window_start"]),
			str(row["window_end"]), str(row["status"]), nullableTime(timeVal(row["processing_at"])),
			nullableString(str(row["last_error"])), timeOrNow(timeVal(row["created_at"])),
			timeOrNow(timeVal(row["updated_at"])))
		if err != nil {
			tr.fail(err)
			return nil
		}
		tr.migrated++
		tr.key("schedule:" + id)
		return nil
	})
}
