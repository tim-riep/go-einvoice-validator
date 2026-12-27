| | go-einvoice-validator | KoSIT Validator 1.6.3 |
|---|---|---|
| Invoices | 1,000,000 | 1,000,000 |
| Total time | 36 min 57 s | 40 min 09 s |
| Invoices per second | 451 | 415 |
| Range over the shards | 380 to 569 | 370 to 506 |
| CPU time per invoice | 7.30 ms | 7.97 ms |
| Median response time | 6.8 ms | 8.0 ms |
| 95th percentile | 17.5 ms | 16.6 ms |
| 99th percentile | 25.2 ms | 21.6 ms |
| Peak memory | 277 MB | 941 MB |
| Failed requests | 0 | 0 |

Shards finished: 20 of 20
Invoices with a different status, recommendation or message code: 0
Results (HTTP status and recommendation): go {'200 accept': 1000000}, java {'200 accept': 1000000}
Machine: Intel(R) Xeon(R) Processor @ 2.30GHz, 4 CPUs, 16 GB, Linux-6.18.44-fc-v5705-x86_64-with-glibc2.39; openjdk version "21.0.13.1" 2026-11-17 (_JAVA_OPTIONS: -XX:+UnlockDiagnosticVMOptions -XX:DisableIntrinsic=_base64_encodeBlock,_base64_decodeBlock); commit 88c9eed; go version go1.27.5 linux/amd64
