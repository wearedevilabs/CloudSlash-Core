# CloudSlash Sample Terraform Infrastructure with Common Waste Patterns
# This file defines infrastructure resources intentionally containing common FinOps waste patterns.

terraform {
  required_version = ">= 1.5.0"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.0"
    }
  }
}

provider "aws" {
  region = "us-east-1"
}

# Waste Pattern 1: Unattached EBS Volumes (High provisioned IOPS)
# Abandoned after instance termination, silently accumulating costs.
resource "aws_ebs_volume" "abandoned_data_volume" {
  availability_zone = "us-east-1a"
  size              = 500
  type              = "gp3"
  iops              = 3000
  throughput        = 250

  tags = {
    Name        = "analytics-temp-processing"
    Environment = "staging"
  }
}

# Waste Pattern 2: Oversized EC2 Instance with Low Utilization
# Running a memory-optimized cluster node for a batch job that completed.
resource "aws_instance" "oversized_dev_server" {
  ami           = "ami-0c55b159cbfafe1f0"
  instance_type = "r5.4xlarge" # 16 vCPU, 128 GiB RAM (~$735/mo)

  root_block_device {
    volume_size = 200
    volume_type = "gp3"
  }

  tags = {
    Name        = "dev-ml-sandbox-abandoned"
    Owner       = "former-intern"
    CostCenter  = "research"
  }
}

# Waste Pattern 3: Idle RDS Multi-AZ Database
# Staging database left running over weekends/months without active connections.
resource "aws_db_instance" "idle_staging_db" {
  allocated_storage    = 100
  db_name              = "staginganalytics"
  engine               = "postgres"
  engine_version       = "15"
  instance_class       = "db.m5.2xlarge"
  multi_az             = true # Doubles instance and storage cost
  skip_final_snapshot  = true
  publicly_accessible = false

  tags = {
    Name        = "staging-postgres-idle"
    Environment = "staging"
  }
}

# Waste Pattern 4: Unattached Elastic IPs (EIPs)
# AWS charges an hourly fee for allocated EIPs that are not associated with a running instance.
resource "aws_eip" "unattached_eip_legacy" {
  domain = "vpc"

  tags = {
    Name = "legacy-nat-fallback"
  }
}

# Waste Pattern 5: Abandoned S3 Bucket without Lifecycle Rules
resource "aws_s3_bucket" "unmanaged_logs_bucket" {
  bucket = "cloudslash-waste-sample-logs-archive"

  tags = {
    Environment = "test"
  }
}
