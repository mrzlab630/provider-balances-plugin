package main

/*
#include <stdint.h>
#include <stdlib.h>
typedef struct { void* ptr; size_t len; } cliproxy_buffer;
typedef struct { uint32_t abi_version; void* host_ctx; void* call; void* free_buffer; } cliproxy_host_api;
typedef int (*cliproxy_plugin_call_fn)(char*, uint8_t*, size_t, cliproxy_buffer*);
typedef void (*cliproxy_plugin_free_fn)(void*, size_t);
typedef void (*cliproxy_plugin_shutdown_fn)(void);
typedef struct {
  uint32_t abi_version;
  cliproxy_plugin_call_fn call;
  cliproxy_plugin_free_fn free_buffer;
  cliproxy_plugin_shutdown_fn shutdown;
} cliproxy_plugin_api;
extern int cliproxyPluginCall(char*, uint8_t*, size_t, cliproxy_buffer*);
extern void cliproxyPluginFree(void*, size_t);
extern void cliproxyPluginShutdown(void);
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"unsafe"

	"gopkg.in/yaml.v3"
)

const pluginID = "provider-balances"
const pluginVersion = "0.10.0"
const pluginRepository = "https://github.com/mrzlab630/provider-balances-plugin"
const apiPath = "/v0/management/provider-balances"
const resourcePath = "/v0/resource/plugins/provider-balances"

var runtimeState struct {
	sync.RWMutex
	store       *providerStore
	stopRefresh context.CancelFunc
	refreshDone chan struct{}
}

type envelope struct {
	OK     bool `json:"ok"`
	Result any  `json:"result,omitempty"`
	Error  any  `json:"error,omitempty"`
}

func main() {}

//export cliproxy_plugin_init
func cliproxy_plugin_init(_ *C.cliproxy_host_api, plugin *C.cliproxy_plugin_api) C.int {
	if plugin == nil {
		return 1
	}
	plugin.abi_version = 1
	plugin.call = C.cliproxy_plugin_call_fn(C.cliproxyPluginCall)
	plugin.free_buffer = C.cliproxy_plugin_free_fn(C.cliproxyPluginFree)
	plugin.shutdown = C.cliproxy_plugin_shutdown_fn(C.cliproxyPluginShutdown)
	return 0
}

//export cliproxyPluginCall
func cliproxyPluginCall(method *C.char, request *C.uint8_t, requestLen C.size_t, response *C.cliproxy_buffer) C.int {
	if response == nil {
		return 1
	}
	response.ptr, response.len = nil, 0
	if method == nil || requestLen > 2<<20 {
		return 1
	}
	var raw []byte
	if request != nil && requestLen > 0 {
		raw = C.GoBytes(unsafe.Pointer(request), C.int(requestLen))
	}
	name := C.GoString(method)
	result, err := callSafely(func() (any, error) { return dispatch(name, raw) })
	out := envelope{OK: err == nil, Result: result}
	if err != nil {
		out.Result = nil
		out.Error = map[string]string{"code": "plugin_error", "message": err.Error()}
	}
	body, err := json.Marshal(out)
	if err != nil {
		return 1
	}
	response.ptr, response.len = C.CBytes(body), C.size_t(len(body))
	return 0
}

// callSafely turns a panic into an ordinary plugin error. The library runs
// inside the host process with its own Go runtime: an unrecovered panic here
// would terminate CLIProxyAPI instead of failing a single call.
func callSafely(fn func() (any, error)) (result any, err error) {
	defer func() {
		if recover() != nil {
			result, err = nil, errors.New("internal plugin error")
		}
	}()
	return fn()
}

//export cliproxyPluginFree
func cliproxyPluginFree(ptr unsafe.Pointer, _ C.size_t) {
	C.free(ptr)
}

//export cliproxyPluginShutdown
func cliproxyPluginShutdown() {
	runtimeState.Lock()
	stopAutoRefreshLocked()
	runtimeState.store = nil
	runtimeState.Unlock()
}

func stopAutoRefreshLocked() {
	if runtimeState.stopRefresh == nil {
		return
	}
	runtimeState.stopRefresh()
	done := runtimeState.refreshDone
	runtimeState.stopRefresh = nil
	runtimeState.refreshDone = nil
	if done != nil {
		<-done
	}
}

func dispatch(method string, raw []byte) (any, error) {
	switch method {
	case "plugin.register", "plugin.reconfigure":
		var request struct {
			ConfigYAML []byte `json:"config_yaml"`
		}
		if err := json.Unmarshal(raw, &request); err != nil {
			return nil, errors.New("invalid plugin configuration")
		}
		var cfg struct {
			DataFile      string `yaml:"data_file"`
			CLIConfigFile string `yaml:"cli_config_file"`
		}
		if err := yaml.Unmarshal(request.ConfigYAML, &cfg); err != nil {
			return nil, errors.New("invalid plugin configuration")
		}
		if cfg.DataFile == "" {
			cfg.DataFile = "data/provider-balances.json"
		}
		path, err := filepath.Abs(cfg.DataFile)
		if err != nil {
			return nil, errors.New("invalid data_file path")
		}
		if cfg.CLIConfigFile != "" {
			cfg.CLIConfigFile, err = filepath.Abs(cfg.CLIConfigFile)
			if err != nil {
				return nil, errors.New("invalid cli_config_file path")
			}
		}
		runtimeState.Lock()
		defer runtimeState.Unlock()
		if runtimeState.store == nil || runtimeState.store.path != path {
			store, err := openStore(path)
			if err != nil {
				return nil, err
			}
			stopAutoRefreshLocked()
			runtimeState.store = store
			refreshCtx, stopRefresh := context.WithCancel(context.Background())
			runtimeState.stopRefresh = stopRefresh
			done := make(chan struct{})
			runtimeState.refreshDone = done
			go func() {
				defer close(done)
				store.autoRefreshLoop(refreshCtx)
			}()
		}
		runtimeState.store.mu.Lock()
		runtimeState.store.cliConfigFile = cfg.CLIConfigFile
		runtimeState.store.mu.Unlock()
		return map[string]any{
			// Schema 6 returns JSON strings unchanged; the UI renders them as text.
			"schema_version": 6,
			"metadata": map[string]any{
				"Name": pluginID, "Version": pluginVersion, "Author": "local",
				"GitHubRepository": pluginRepository,
				"ConfigFields": []map[string]string{
					{"Name": "data_file", "Type": "string", "Description": "Server file for provider credentials and saved balances. Default: data/provider-balances.json"},
					{"Name": "cli_config_file", "Type": "string", "Description": "Optional active CLIProxyAPI configuration for the OpenUncensored API key"},
				},
			},
			"capabilities": map[string]bool{"management_api": true},
		}, nil
	case "management.register":
		return map[string]any{
			"routes": []any{
				map[string]string{"Method": "GET", "Path": apiPath + "/providers"},
				map[string]string{"Method": "GET", "Path": apiPath + "/pricing"},
				map[string]string{"Method": "PUT", "Path": apiPath + "/providers"},
				map[string]string{"Method": "DELETE", "Path": apiPath + "/providers"},
				map[string]string{"Method": "POST", "Path": apiPath + "/refresh"},
			},
			"resources": []any{
				map[string]string{"Path": "/balances", "Menu": "Балансы поставщиков", "Description": "Балансы аккаунтов и сравнение цен моделей"},
				map[string]string{"Path": "/app.js"},
				map[string]string{"Path": "/pricing.js"},
				map[string]string{"Path": "/styles.css"},
			},
		}, nil
	case "management.handle":
		var request managementRequest
		if err := json.Unmarshal(raw, &request); err != nil {
			return nil, errors.New("invalid management request")
		}
		runtimeState.RLock()
		store := runtimeState.store
		runtimeState.RUnlock()
		return handleManagement(store, request), nil
	default:
		return nil, errors.New("unsupported plugin method")
	}
}
