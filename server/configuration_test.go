package main

import (
	"errors"
	"testing"

	"github.com/mattermost/mattermost/server/public/plugin/plugintest"
	"github.com/mattermost/mattermost/server/public/plugin/plugintest/mock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfigurationLoad(t *testing.T) {
	api := &plugintest.API{}
	t.Cleanup(func() { api.AssertExpectations(t) })
	api.On("LoadPluginConfiguration", mock.Anything).Return(nil)
	p := &Plugin{}
	p.SetAPI(api)
	assert.NotNil(t, p.getConfiguration())

	require.NoError(t, p.OnConfigurationChange())
	loaded := p.getConfiguration()
	assert.Same(t, loaded, p.configuration)
	// Configurations with live settings are immutable after publication.
	assert.Panics(t, func() { p.setConfiguration(loaded) })
}

func TestConfigurationLoadFailurePreservesActiveSettings(t *testing.T) {
	api := &plugintest.API{}
	t.Cleanup(func() { api.AssertExpectations(t) })
	api.On("LoadPluginConfiguration", mock.Anything).Return(errors.New("configuration unavailable"))
	p := &Plugin{}
	p.SetAPI(api)
	active := &configuration{}
	p.setConfiguration(active)
	require.ErrorContains(t, p.OnConfigurationChange(), "failed to load plugin configuration")
	assert.Same(t, active, p.getConfiguration())
}
