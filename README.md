# Exploing MicroVMs on AWS Lambda

Have ever heard about MicroVM or the popular runtime like [Firecracker](https://firecracker-microvm.github.io)?

MicroVM (micro virtual machine) is a lightweight VM that boots in milliseconds, uses little memory, and runs its own guest kernel. One popular MicroVM implementation is Firecracker, an open-source VMM developed by [AWS](https://aws.amazon.com/blogs/aws/firecracker-lightweight-virtualization-for-serverless-computing/
) to create and manage lightweight microVMs.

AWS just launched a new product called Lambda MicroVMs in July 2026. You can read more about it here: [AWS announcement](https://aws.amazon.com/blogs/compute/announcing-lambda-microvms-serverless-compute-environments-with-vm-level-isolation-and-near-instant-startup/)

This repo is a bunch of implementations for AWS Lambda MicroVMs.
