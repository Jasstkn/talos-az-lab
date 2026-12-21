# Cost estimate and approval gate

Azure Retail Prices API queried 2026-12-21, EUR, pay-as-you-go, Sweden Central,
730 hours/month; the LB meter is global. Prices are illustrative, not a quote.

| Meter | Unit price | Estimated monthly |
|---|---:|---:|
| 3 x Linux Standard_B2als_v2 | EUR 0.0355/hour each | EUR 77.75 |
| 3 x E4 LRS Standard SSD, 32 GiB | EUR 2.1877/month each | EUR 6.56 |
| Standard LB included rules | EUR 0.0228/hour | EUR 16.64 |
| Standard static IPv4 | EUR 0.0046/hour | EUR 3.36 |
| **Subtotal** | | **EUR 104.31** |

This omits disk transactions (E4 LRS EUR 0.0018 per 10,000), LB data
processing (global EUR 0.0046/GB), internet egress, storage, Key Vault
operations, image/page blobs, backups, logs, temporary router compute/disk,
tax/VAT and any optional services. Rates, currency, billing rounding, usage,
and subscription discounts/credits can change; confirm effective and
subscription prices before approval. The subtotal is **not** a guarantee that
the EUR 130 budget will be met.

Source: [Azure Retail Prices API](https://learn.microsoft.com/en-us/rest/api/cost-management/retail-prices/azure-retail-prices).
Check SKU capacity and quota independently. Set budget notifications at 70%,
90%, 100%; these do not stop spending. Deallocated VMs still incur disk and
other charges; the state resource group remains billable.
