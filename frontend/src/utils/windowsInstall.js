// Start of the Windows install command for a server whose certificate Windows does not trust.
// The policy is compiled because .NET may check the certificate on a thread that has no
// PowerShell runspace, where a script block fails with "An unexpected error occurred on a send".
// The install script contains the same class; the env var makes it, and the agent, skip the check too.
export const WINDOWS_TRUST_ALL_CLASS =
	"using System.Net; using System.Security.Cryptography.X509Certificates; public class PatchMonTrustAll : ICertificatePolicy { public bool CheckValidationResult(ServicePoint s, X509Certificate c, WebRequest r, int p) { return true; } }";

export const WINDOWS_SSL_BYPASS = [
	'$env:PATCHMON_SKIP_SSL_VERIFY = "true"',
	"[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12",
	`if (-not ("PatchMonTrustAll" -as [type])) { Add-Type '${WINDOWS_TRUST_ALL_CLASS}' }`,
	"[Net.ServicePointManager]::ServerCertificateValidationCallback = $null",
	"[Net.ServicePointManager]::CertificatePolicy = New-Object PatchMonTrustAll",
	"",
].join("; ");
