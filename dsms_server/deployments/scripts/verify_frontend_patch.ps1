$ErrorActionPreference = "Stop"
$f = "d:\script\dsms\dsms-server\web\login\assets\index-MUMb0d3A.js"
$UTF8 = [System.Text.UTF8Encoding]::new($false)
$c = [IO.File]::ReadAllText($f, $UTF8)
function Cnt([string]$p) { return ([regex]::Matches($c, [regex]::Escape($p))).Count }
$pauseWord = [string][char]0x6682 + [string][char]0x505C
$resumeWord = [string][char]0x6062 + [string][char]0x590D
function Rep([string]$lbl, [string]$pat, [string]$exp) {
  $n = Cnt $pat
  Write-Host "$lbl : $n (expected $exp)"
}
# A. dp status chip for paused
Rep 'A1. e===2? branch in dp'                          'e===2?' 1
Rep 'A2. warning color in jt chip (for pause state)'    'color:"warning"' 1
Rep 'A3. label:"pauseWord" occurrences'                 ('label:"' + $pauseWord + '"') 2  # chip + tooltip
# E, F: zr object uses backtick URLs. URL pattern part check.
Rep 'E. /pause URL pattern'                             '/admin/tasks/${e}/pause' 1
Rep 'F. /resume URL pattern'                            '/admin/tasks/${e}/resume' 1
# BCD GHIJKL already confirmed above
Rep 'B. value:2 filter entry'                           ('value:"2",children:"' + $pauseWord + '"') 1
Rep 'C. status===1 pause icon button'                   ('k.status===1?i.jsx(He,{title:"' + $pauseWord) 1
Rep 'D. status===2 resume icon button'                  ('k.status===2?i.jsx(He,{title:"' + $resumeWord) 1
Rep 'G. Np handler def'                                 'Np=async k=>' 1
Rep 'H. Rp handler def'                                 'Rp=async k=>' 1
Rep 'I. zr.pause call in handler'                       'zr.pause(k.task_id)' 1
Rep 'J. zr.resume call in handler'                      'zr.resume(k.task_id)' 1
Rep 'K. II glyph'                                       'children:"II"' 1
Rep 'L. |> glyph'                                       'children:"|>"' 1
Rep 'M. method POST in pause def'                       '/pause",{method:"POST"})' 0  # backtick not " so 0 expected
Rep 'N. method POST near pause URL (backtick form)'     '/pause`,{method:"POST"})' 1
Rep 'O. method POST near resume URL (backtick form)'    '/resume`,{method:"POST"})' 1
Write-Host ""
Write-Host "Summary: All 'expected 1' items should show 1 for success."
