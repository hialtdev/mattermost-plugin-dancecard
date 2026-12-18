package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/lib/pq"
	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/pluginapi/testhelper"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/hialtdev/mattermost-plugin-dancecard/server/calendar"
)

// Commands target only containers created by this testhelper lease.
func sqlDocker(t *testing.T, args ...string) []byte {
	t.Helper()
	out, err := exec.Command("docker", args...).Output()
	require.NoError(t, err, "docker %s", args[0])
	return out
}

func TestSQLActivationRecovery(t *testing.T) {
	th := testhelper.Setup(t)
	ctx := t.Context()
	image := os.Getenv("MM_TEST_IMAGE")
	if image == "" {
		image = "mattermost/mattermost-enterprise-edition:latest"
	}
	u, err := url.Parse(th.ServerURL)
	require.NoError(t, err)
	var mmID string
	for line := range strings.SplitSeq(string(sqlDocker(t, "ps", "--format", "{{.ID}} {{.Ports}}")), "\n") {
		if strings.Contains(line, ":"+u.Port()+"->8065/tcp") {
			mmID = strings.Fields(line)[0]
		}
	}
	require.NotEmpty(t, mmID)
	var info []struct {
		Config          struct{ Env []string }
		NetworkSettings struct{ Networks map[string]json.RawMessage }
	}
	require.NoError(t, json.Unmarshal(sqlDocker(t, "inspect", mmID), &info))
	env := map[string]string{}
	for _, entry := range info[0].Config.Env {
		k, v, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(k, "MM_") {
			env[k] = v
		}
	}
	var network string
	for n := range info[0].NetworkSettings.Networks {
		network = n
	}
	pgIDs := strings.Fields(string(sqlDocker(t, "ps", "-q", "--filter", "network="+network, "--filter", "ancestor=postgres:15-alpine")))
	require.Len(t, pgIDs, 1)
	pgPort := strings.Split(strings.TrimSpace(string(sqlDocker(t, "port", pgIDs[0], "5432/tcp"))), "\n")[0]
	_, pgPort, _ = strings.Cut(pgPort, ":")
	db, err := sql.Open("postgres", fmt.Sprintf("postgres://mmuser:mostest@127.0.0.1:%s/mattermost_test?sslmode=disable", pgPort))
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	require.NoError(t, db.Ping())
	sibling, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{ContainerRequest: testcontainers.ContainerRequest{Image: image, Env: env, Networks: []string{network}, ExposedPorts: []string{"8065/tcp"}, WaitingFor: wait.ForHTTP("/api/v4/system/ping").WithPort("8065/tcp").WithStartupTimeout(120 * time.Second)}, Started: true})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sibling.Terminate(context.Background())) })
	host, err := sibling.Host(ctx)
	require.NoError(t, err)
	port, err := sibling.MappedPort(ctx, "8065/tcp")
	require.NoError(t, err)
	second := model.NewAPIv4Client("http://" + host + ":" + port.Port())
	second.SetToken(th.AdminClient.AuthToken)
	files, err := filepath.Glob("../dist/*.tar.gz")
	require.NoError(t, err)
	require.Len(t, files, 1)
	f, err := os.Open(files[0])
	require.NoError(t, err)
	_, _, err = second.UploadPlugin(ctx, f)
	require.NoError(t, err)
	require.NoError(t, f.Close())
	clients := []*model.Client4{th.AdminClient, second}
	disable := func() {
		for _, c := range clients {
			_, e := c.DisablePlugin(ctx, testhelper.PluginID())
			require.NoError(t, e)
		}
	}
	activateBoth := func() {
		var wg sync.WaitGroup
		errs := make([]error, 2)
		start := make(chan struct{})
		for i, c := range clients {
			wg.Add(1)
			go func(i int, c *model.Client4) {
				defer wg.Done()
				<-start
				_, errs[i] = c.EnablePlugin(ctx, testhelper.PluginID())
			}(i, c)
		}
		close(start)
		wg.Wait()
		for _, e := range errs {
			require.NoError(t, e)
		}
	}
	disable()
	dropCalendarTables := func() {
		// This database belongs to the testhelper lease. Discover all plugin
		// tables so new migrations cannot leave foreign-key dependents behind.
		_, e := db.Exec(`DO $$
		DECLARE owned_table record;
		BEGIN
			FOR owned_table IN SELECT schemaname, tablename FROM pg_tables
				WHERE schemaname = 'public' AND starts_with(tablename, 'dancecard_')
			LOOP
				EXECUTE format('DROP TABLE IF EXISTS %I.%I CASCADE', owned_table.schemaname, owned_table.tablename);
			END LOOP;
		END $$`)
		require.NoError(t, e)
	}
	dropCalendarTables()
	activateBoth()
	var version int
	require.NoError(t, db.QueryRow("SELECT version FROM dancecard_schema WHERE id=1").Scan(&version))
	require.Equal(t, calendar.SQLSchemaVersion, version)
	t.Log("SQL schema: concurrent real plugin activation passed")
	// Two production SDK-backed instances race the final slot. Seed via the same
	// store against this disposable DB to avoid 499 unrelated HTTP setup requests.
	store := calendar.NewSQLStore(db)
	fields := calendar.EventFields{Title: "capacity", AllDay: true, StartDate: "2026-03-01", EndDate: "2026-03-02"}
	for range 499 {
		require.NoError(t, store.Create(calendar.Event{ID: model.NewId(), ChannelID: th.Channel.Id, CreatorID: th.AdminUser.Id, EventFields: fields, CreatedAt: 1, UpdatedAt: 1}))
	}
	payload, err := json.Marshal(fields)
	require.NoError(t, err)
	codes := make([]int, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i, c := range clients {
		wg.Add(1)
		go func(i int, c *model.Client4) {
			defer wg.Done()
			<-start
			req, e := http.NewRequestWithContext(ctx, "POST", c.URL+"/plugins/"+testhelper.PluginID()+"/api/v1/channels/"+th.Channel.Id+"/events", bytes.NewReader(payload))
			if e != nil {
				t.Error(e)
				return
			}
			req.Header.Set("Authorization", "Bearer "+c.AuthToken)
			resp, e := http.DefaultClient.Do(req)
			if e != nil {
				t.Error(e)
				return
			}
			defer func() { _ = resp.Body.Close() }()
			_, _ = io.Copy(io.Discard, resp.Body)
			codes[i] = resp.StatusCode
		}(i, c)
	}
	close(start)
	wg.Wait()
	require.True(t, (codes[0] == 201 && codes[1] == 400) || (codes[1] == 201 && codes[0] == 400), "statuses: %v", codes)
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM dancecard_events WHERE channel_id=$1", th.Channel.Id).Scan(&count))
	require.Equal(t, 500, count)
	t.Logf("SQL capacity: two SDK processes statuses=%v, exactly 500 events", codes)

	// Pause activation after its first CREATE TABLE using a test-database-only
	// event trigger. Kill the actual plugin process, not a transaction mock.
	disable()
	dropCalendarTables()
	_, err = db.Exec(`CREATE FUNCTION dancecard_test_pause() RETURNS event_trigger LANGUAGE plpgsql AS $$ BEGIN IF EXISTS(SELECT 1 FROM pg_event_trigger_ddl_commands() WHERE object_identity='public.dancecard_channels') THEN PERFORM pg_advisory_xact_lock(1128350798,99); END IF; END $$`)
	require.NoError(t, err)
	_, err = db.Exec("CREATE EVENT TRIGGER dancecard_test_pause ON ddl_command_end EXECUTE FUNCTION dancecard_test_pause()")
	require.NoError(t, err)
	// Pull the tiny diagnostic image before pausing activation.
	sqlDocker(t, "pull", "busybox:1.37.0")
	lock, err := db.Conn(ctx)
	require.NoError(t, err)
	defer func() { _ = lock.Close() }()
	_, err = lock.ExecContext(ctx, "SELECT pg_advisory_lock(1128350798,99)")
	require.NoError(t, err)
	activation := make(chan error, 1)
	go func() { _, e := th.AdminClient.EnablePlugin(ctx, testhelper.PluginID()); activation <- e }()
	var pid int
	require.Eventually(t, func() bool {
		e := db.QueryRow("SELECT pid FROM pg_stat_activity WHERE datname=current_database() AND wait_event='advisory' AND query LIKE 'CREATE TABLE dancecard_channels%' LIMIT 1").Scan(&pid)
		return e == nil
	}, 20*time.Second, 100*time.Millisecond)
	sqlDocker(t, "run", "--rm", "--pid=container:"+mmID, "busybox:1.37.0", "sh", "-c", "pids=$(pidof plugin-linux-amd64); test -n \"$pids\" && kill -9 $pids")
	_, err = lock.ExecContext(ctx, "SELECT pg_advisory_unlock(1128350798,99)")
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		var active bool
		e := db.QueryRow("SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE pid=$1 AND xact_start IS NOT NULL)", pid).Scan(&active)
		return e == nil && !active
	}, 70*time.Second, 200*time.Millisecond)
	select {
	case <-activation:
	case <-time.After(10 * time.Second):
		t.Fatal("activation request did not finish after plugin death")
	}
	_, err = db.Exec("DROP EVENT TRIGGER dancecard_test_pause")
	require.NoError(t, err)
	_, err = db.Exec("DROP FUNCTION dancecard_test_pause()")
	require.NoError(t, err)
	// The server may already have restarted the failed plugin; explicitly
	// reactivate both to prove a complete recoverable schema either way.
	disable()
	activateBoth()
	require.NoError(t, db.QueryRow("SELECT version FROM dancecard_schema WHERE id=1").Scan(&version))
	require.Equal(t, calendar.SQLSchemaVersion, version)
	require.NoError(t, db.QueryRow("SELECT count(*) FROM dancecard_events").Scan(&count))
	require.Zero(t, count)
	t.Log("SQL recovery: SIGKILL during migration released transaction/locks; reactivation succeeded without a partial schema")
}
