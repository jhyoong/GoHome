# Troubleshooting

## Windows Defender False Positive

Windows Defender may flag gohome as a trojan. This is a false positive caused by the binary's legitimate coding agent features (shell execution, file writes, API communication) overlapping with malware behavioral patterns. Release binaries for Windows are built natively and not stripped, which lowers the risk.

To work around it, add an exclusion for the binary. In **Windows Security**, go to **Virus & threat protection** > **Manage settings** > **Exclusions** > **Add an exclusion** > **File**, and select `gohome.exe`. Or, in an administrator PowerShell:

```powershell
Add-MpPreference -ExclusionPath "C:\path\to\gohome.exe"
```
