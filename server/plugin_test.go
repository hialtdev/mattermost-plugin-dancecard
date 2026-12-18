package main

import (
	"errors"
	"testing"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
	"github.com/mattermost/mattermost/server/public/plugin/plugintest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type commandResult struct {
	response *model.CommandResponse
	err      error
	args     *model.CommandArgs
}

func (c *commandResult) Handle(_ *plugin.Context, args *model.CommandArgs) (*model.CommandResponse, error) {
	c.args = args
	return c.response, c.err
}

func TestExecuteCommandDelegation(t *testing.T) {
	args := &model.CommandArgs{Command: "/letsdance"}
	expected := &model.CommandResponse{ResponseType: model.CommandResponseTypeEphemeral, Text: "help"}
	handler := &commandResult{response: expected}
	p := &Plugin{commandClient: handler}
	response, err := p.ExecuteCommand(nil, args)
	require.Nil(t, err)
	assert.Same(t, expected, response)
	assert.Same(t, args, handler.args)

	handler.err = errors.New("command unavailable")
	response, err = p.ExecuteCommand(nil, args)
	require.NotNil(t, err)
	assert.Nil(t, response)
	assert.Equal(t, 500, err.StatusCode)
	assert.Equal(t, "plugin.command.execute_command.app_error", err.Id)
}

// Successful activation and registration are checked against real servers.
func TestActivationMissingDriver(t *testing.T) {
	p := &Plugin{}
	p.SetAPI(&plugintest.API{})
	require.ErrorContains(t, p.OnActivate(), "no db driver")
	require.NoError(t, p.OnDeactivate())
	require.NoError(t, (&Plugin{}).OnDeactivate())
}
