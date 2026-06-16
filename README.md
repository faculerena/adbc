# adbc

TUI for managing wireless ADB devices. Save device IPs, then
connect or pair with the ADB port. Support multiple devices.

Config is stored at `~/.config/adbc/devices.json`

Supports `scrcpy` to get screen mirroring (press `s`).
 
## Build & run

```sh
go build -o adbc .
./adbc

# or install 
go install .
```
