$ErrorActionPreference = "Stop"
$f = "d:\script\dsms\dsms-server\web\login\assets\index-MUMb0d3A.js"
$lines = [IO.File]::ReadAllLines($f)
Write-Host "Total lines: $($lines.Length)"
for ($i = 0; $i -lt $lines.Length; $i++) {
  if ($lines[$i].Contains('/admin/tasks/')) {
    Write-Host ("Line {0} len={1}" -f ($i+1), $lines[$i].Length)
    # find task api pattern: remove:...DELETE
    $l = $lines[$i]
    $idx = $l.IndexOf("remove:")
    if ($idx -ge 0) {
      $s = [Math]::Max(0, $idx - 100)
      $len = [Math]::Min(800, $l.Length - $s)
      Write-Host "  remove@$idx : ..."
      Write-Host $l.Substring($s, $len)
      Write-Host "..."
    }
    # Also find the status filter and action buttons to confirm patterns
    foreach ($p in @('value:"1",children:"启用"}),i.jsx(we,{value:"0",children:"禁用"})]})', 'title:"编辑",children:i.jsx(_e,{size:"small",onClick:()=>F(k)')) {
      $pi = $l.IndexOf($p)
      if ($pi -ge 0) { Write-Host "  anchor [$p] at $pi" }
    }
  }
}

# And the dp function location
for ($i = 0; $i -lt $lines.Length; $i++) {
  if ($lines[$i].Contains('function dp({status:e})')) {
    $idx = $lines[$i].IndexOf('function dp({status:e})')
    Write-Host ("dp at Line {0} idx={1}" -f ($i+1), $idx)
    Write-Host $lines[$i].Substring($idx, [Math]::Min(400, $lines[$i].Length - $idx))
  }
}

# confirm icons: find which line has Material icons Pause and PlayArrow
# Pattern would be something like "Pause" "PlayArrow" string in imports
for ($i = 0; $i -lt $lines.Length; $i++) {
  if ($lines[$i].Contains('Pause') -or $lines[$i].Contains('PlayArrow')) {
    Write-Host ("Pause/PlayArrow at Line {0} len={1}  sample=" -f ($i+1), $lines[$i].Length)
  }
}
