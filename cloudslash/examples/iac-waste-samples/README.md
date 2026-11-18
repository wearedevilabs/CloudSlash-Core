# Infrastructure-as-Code Waste Samples

This directory provides Terraform configurations that simulate typical real-world infrastructure waste patterns. These samples are designed for testing CloudSlash static analysis and plan scanning without needing to provision expensive live resources.

## Waste Patterns Highlighted

1. **Orphaned / Unattached Storage (`aws_ebs_volume`)**:
   - 500 GB GP3 volume with 3000 IOPS unattached to any compute instance.
   - Cost: ~$40–$60/month per disk.
2. **Oversized / Over-Provisioned Compute (`aws_instance`)**:
   - `r5.4xlarge` provisioned for staging/development testing.
   - Cost: ~$735/month.
3. **Idle Multi-AZ RDS Instances (`aws_db_instance`)**:
   - Multi-AZ `db.m5.2xlarge` database running in staging without connection pools or traffic.
   - Cost: ~$500–$800/month.
4. **Unattached Elastic IP (`aws_eip`)**:
   - Idle allocated static IPv4 addresses charged by AWS when unattached.
   - Cost: ~$3.60/month each.
5. **Storage Without Lifecycle Policies (`aws_s3_bucket`)**:
   - S3 bucket accumulating logs without automated tiering to Glacier or expiration.

## How to Test with CloudSlash

### Scanning Terraform State
If you generate a Terraform plan or state file:
```bash
# Generate plan JSON:
terraform plan -out=tfplan
terraform show -json tfplan > tfplan.json

# Scan with CloudSlash:
cloudslash scan --tfstate tfplan.json
```

### Static Analysis
Run CloudSlash static IaC checks:
```bash
cloudslash scan --tf-dir .
```
