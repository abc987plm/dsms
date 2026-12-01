$ErrorActionPreference = "Stop"
$f = "d:\script\dsms\dsms-server\web\login\assets\index-MUMb0d3A.js"
$lines = [IO.File]::ReadAllLines($f)

# (A) Task API object in line 72 (0-indexed 71) - find remove:DELETE /admin/tasks pattern
$l = $lines[71]
Write-Host "=== Line 72 (api layer) len=$($l.Length) ==="
foreach ($kw in @('remove:e=>Ce(`/admin/tasks/${e}`)', 'remove:e=>Ce("/admin/tasks/"', 'tasks/remove', 'bind:e=>Ce', 'unbind:e=>Ce', 'detail:e=>Ce', 'task_id')) {
  $pi = $l.IndexOf($kw)
  if ($pi -ge 0) {
    Write-Host "  [$kw] at $pi"
    $s = [Math]::Max(0, $pi - 200)
    $len = [Math]::Min(1500, $l.Length - $s)
    Write-Host "  ctx: $($l.Substring($s, $len))"
    Write-Host "---"
  }
}

# (B) Which line has tasks page? bound_servers
for ($i = 0; $i -lt $lines.Length; $i++) {
  if ($lines[$i].Contains('bound_servers')) {
    Write-Host ("bound_servers at Line {0} len={1}" -f ($i+1), $lines[$i].Length)
    $m = $lines[$i]
    foreach ($p in @('value:"1",children:"启用"}),i.jsx(we,{value:"0",children:"禁用"})]})', 'title:"编辑",children:i.jsx(_e,{size:"small",onClick:()=>F(k)', ';return i.jsxs(ye,{children:[i.jsxs(ye,{sx:{display:"flex",alignItems:"center",gap:1.5,mb:2,flexWrap:"wrap"},children:[i.jsxs(oe,{variant:"h6",sx:{mr:"auto",fontWeight:600},children:["任务管理"')) {
      $pi = $m.IndexOf($p)
      if ($pi -ge 0) { Write-Host "  anchor at pos=$pi  pattern=[$($p.Substring(0,[Math]::Min(40,$p.Length)))]" }
    }
  }
}

# (C) Icon name check: find Pause / PlayArrow usage. Search line 20 (mdi imports) for the minified var names
# Actually line 20 has "Pause"/"PlayArrow" text. These are probably the original names.
$l20 = $lines[19]
Write-Host "`n=== Line 20 (imports?) len=$($l20.Length) ==="
foreach ($kw in @('Pause', 'PlayArrow', 'PauseCircle', 'PlayCircleFilled')) {
  $pi = $l20.IndexOf($kw)
  if ($pi -ge 0) {
    Write-Host "  [$kw] at $pi"
    $s = [Math]::Max(0, $pi - 80)
    $len = [Math]::Min(300, $l20.Length - $s)
    Write-Host "  ctx: $($l20.Substring($s, $len))"
    Write-Host "---"
  }
}
