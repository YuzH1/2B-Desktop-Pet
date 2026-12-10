# Troubleshooting only; this builds a private fixture, never a release asset.
$ErrorActionPreference = 'Stop'
$oldSource = Join-Path $env:RUNNER_TEMP '2B v1.9.4 diagnostic fixture'
git clone --quiet --depth=1 --branch v1.9.4 https://github.com/YuzH1/2B-Desktop-Pet.git $oldSource
if ($LASTEXITCODE -ne 0) { exit 1 }
if ((git -C $oldSource rev-parse HEAD).Trim() -ne '5e5e8a500831d8b2bbc54e2c5768429a94bb4551') {
  throw 'Unexpected v1.9.4 fixture source'
}
$traceSource = @'
package main
import ("fmt"; "os"; "time")
func traceBootstrap(format string, args ...any) {
  path:=os.Getenv("TWO_B_HARNESS_TRACE")
  f,e:=os.OpenFile(path,os.O_CREATE|os.O_APPEND|os.O_WRONLY,0600)
  if e==nil {
    fmt.Fprintf(f,"%s %s\n",time.Now().Format(time.RFC3339Nano),fmt.Sprintf(format,args...))
    _=f.Close()
  }
}
'@
Set-Content -Path (Join-Path $oldSource 'bootstrap_diagnostic_windows.go') -Value $traceSource
Push-Location $oldSource
try {
  $p = Join-Path $oldSource 'main_windows.go'
  $s = Get-Content -Raw $p
  $s = $s.Replace('if repo, root, _ := localUpdateChannel(); root != "" {','if repo, root, e := localUpdateChannel(); root != "" { traceBootstrap("startup repo=%s root=%s app=%s error=%v",repo,root,appVersion,e)')
  $s = $s.Replace('a.beginUpdateHandoff(repo, root, path, selected, true)','traceBootstrap("selection matched: %+v path=%s",selected,path); a.beginUpdateHandoff(repo, root, path, selected, true)')
  Set-Content -Path $p -Value $s
  $p = Join-Path $oldSource 'update_windows.go'
  $s = Get-Content -Raw $p
  $s = $s.Replace('err := matchesFile(path, data, runtime.GOARCH)','err := matchesFile(path, data, runtime.GOARCH); traceBootstrap("matchesFile: %v",err)')
  $s = $s.Replace('err = markInternetFile(path, repo)','err = markInternetFile(path, repo); traceBootstrap("markInternetFile: %v",err)')
  $s = $s.Replace('return updateReply{repo: repo, started: true, err: err}','traceBootstrap("restart returned: %v",err); return updateReply{repo: repo, started: true, err: err}')
  Set-Content -Path $p -Value $s
  $p = Join-Path $oldSource 'update_restart_windows.go'
  $s = Get-Content -Raw $p
  $s = $s.Replace('process, err := openStagedProcess(owner, path, arg)','traceBootstrap("calling ShellExecuteEx"); process, err := openStagedProcess(owner, path, arg); traceBootstrap("ShellExecuteEx returned process=%d err=%v",process,err)')
  $s = $s.Replace('if eventSet(ticket.ready) && visibleReplacement(uint32(pid)) {','if eventSet(ticket.ready) && visibleReplacement(uint32(pid)) { traceBootstrap("replacement %d visible",pid)')
  Set-Content -Path $p -Value $s
  $out = Join-Path $env:RUNNER_TEMP '2B-v1.9.4-traced.exe'
  go build -buildvcs=false -trimpath -ldflags '-s -w -H=windowsgui -X main.appVersion=v1.9.4 -X main.releaseRepo=yuzh1/2b-desktop-pet' -o $out .
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally {
  Pop-Location
}
$env:TWO_B_OLD_EXE = $out
go test -buildvcs=false -count=1 -v -timeout=3m -run '^TestWindowsUpdateHandoff$' .
