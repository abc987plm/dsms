$ErrorActionPreference = "Stop"
$f = "d:\script\dsms\dsms-server\web\login\assets\index-MUMb0d3A.js"
$lines = [IO.File]::ReadAllLines($f)
$enc = [System.Text.UTF8Encoding]::new($false)

# ========== zr Task API in line 72 (idx 71) ============================
$L = $lines[71]
$zrStart = $L.IndexOf('zr={')
Write-Host "zr starts at: $zrStart"
# find end heuristically: zr object should end before the next top-level API like Bi={ or Kn={
$biPos = $L.IndexOf('},Bi=', $zrStart)
$knPos = $L.IndexOf('},Kn=', $zrStart)
$endMarker = -1
if ($biPos -gt 0 -and $knPos -gt 0) { $endMarker = [Math]::Min($biPos, $knPos) }
elseif ($biPos -gt 0) { $endMarker = $biPos }
elseif ($knPos -gt 0) { $endMarker = $knPos }
if ($endMarker -lt 0) { $endMarker = [Math]::Min($zrStart + 2500, $L.Length) }
Write-Host "endMarker at: $endMarker (Bi=$biPos Kn=$knPos)"
$zrBlock = $L.Substring($zrStart, $endMarker - $zrStart + 1)
Write-Host "=== zr (Task API) ==="
Write-Host $zrBlock
Write-Host ""

# ========== Line 205 (idx 204) = tasks page, ASCII anchors only =======
$T = $lines[204]
Write-Host "=== Line 205 (tasks page) len=$($T.Length) ==="

# (A) status filter: all-state/value 1/value 0
foreach ($p in @('value:""', 'value:"1"', 'value:"0"', 'size:"small",placeholder:', 'size:"small",sx:{width:110}')) {
  $pi = $T.IndexOf($p)
  if ($pi -ge 0) { Write-Host "  filter [$p] -> pos $pi" }
}
# print the status filter block
$wid = $T.IndexOf('width:110')
if ($wid -ge 0) {
  Write-Host "--- filter block ---"
  $s = [Math]::Max(0, $wid - 200)
  $len = [Math]::Min(500, $T.Length - $s)
  Write-Host $T.Substring($s, $len)
  Write-Host "---"
}

# (B) row action buttons around DELETE/EDIT/DETAIL
foreach ($p in @('title:"', 'Pv,{', 'ho,{', 'vr,{', 'i.jsx(N,{sx:{whiteSpace:"nowrap"')) {
  $pi = $T.IndexOf($p)
  if ($pi -ge 0) { Write-Host "  action icon [$p] -> pos $pi" }
}
# search multiple occurrences of title
$srch = 'title:"'
$i = 0
$pos = 0
while ($i -lt 20) {
  $pos = $T.IndexOf($srch, $pos + 1)
  if ($pos -lt 0) { break }
  $cap = $T.Substring($pos, [Math]::Min(140, $T.Length - $pos))
  Write-Host "  title#$i @$pos : ...$cap"
  $i++
}

# (C) unbind handler
$re = $T.IndexOf('re=async k=>')
Write-Host "re handler start: $re"
if ($re -ge 0) {
  $len = [Math]::Min(1500, $T.Length - $re)
  Write-Host "--- re + following ---"
  Write-Host $T.Substring($re, $len)
  Write-Host "---"
}
