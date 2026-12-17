.PHONY: clean-consumer kubernetes

clean-consumer:
	./scripts/check-clean-consumer.sh

kubernetes:
	./scripts/check-kubernetes.sh
