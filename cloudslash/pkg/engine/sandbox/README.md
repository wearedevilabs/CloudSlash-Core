# Plugin Sandboxing with seccomp-BPF

This package provides seccomp-BPF sandboxing for CloudSlash plugins on Linux systems.

## Overview

The sandbox package implements secure execution of plugins using Linux's seccomp-BPF (Berkeley Packet Filter) facility. This allows fine-grained control over which system calls plugins can make, significantly reducing the potential damage from malicious or buggy plugins.

## Features

- **Platform-specific**: Only active on Linux systems (other platforms gracefully degrade)
- **Default-deny policy**: Starts with blocking all syscalls, only allowing essential ones
- **Configurable policies**: Custom syscall policies can be defined per plugin
- **Integration with plugin system**: Works with the existing HashiCorp go-plugin architecture

## How it works

1. **Seccomp Filter Creation**: The `Sandbox` struct builds a BPF filter based on a syscall policy
2. **Policy Definition**: Policies define allowed and denied syscalls with a default action
3. **Filter Application**: The filter is applied to processes before they execute plugin code
4. **Violation Handling**: Syscall violations result in configurable actions (errno, kill, etc.)

## Security Model

### Default Allowed Syscalls
- Basic I/O: `read`, `write`, `open`, `close`
- Memory management: `mmap`, `mprotect`, `munmap`, `brk`
- Process lifecycle: `exit`, `exit_group`
- Signal handling: `rt_sigaction`, `rt_sigprocmask`, `sigaltstack`
- Basic process info: `getuid`, `getpid`, etc.
- File system access: `stat`, `access`

### Explicitly Denied Syscalls
- Privileged operations: `mount`, `umount`, `reboot`, `ptrace`
- Network operations: `socket`, `bind`, `connect` (configurable)
- System administration: `acct`, `iopl`, `ioperm`

## Usage

### Basic Sandbox Creation
```go
sandbox, err := sandbox.WithPluginDefaults()
if err != nil {
    // Handle error
}
err = sandbox.Apply()
```

### Custom Policy
```go
allowed := []string{"read", "write", "open", "close"}
denied := []string{"mount", "ptrace"}

sandbox, err := sandbox.WithCustomPolicy(allowed, denied)
if err != nil {
    // Handle error
}
err = sandbox.Apply()
```

## Integration Points

### Plugin Execution
The sandboxing is integrated with plugin execution through the `SandboxedPluginExecutor`:

```go
executor := sandbox.NewSandboxedPluginExecutor(true)
provider, client, err := executor.LoadProvider("/path/to/plugin")
```

## Limitations

1. **Linux-only**: seccomp-BPF is a Linux-specific feature
2. **Process-level**: Filters apply to entire processes, not goroutines
3. **Performance overhead**: Initial filter setup has minor overhead
4. **Plugin cooperation**: Plugins must be designed to work within syscall restrictions

## Testing

Run the sandbox tests with:
```bash
go test ./pkg/engine/sandbox/ -v
```

Note that full sandbox functionality can only be tested on Linux systems.