package main

import v1 "k8s.io/api/core/v1"

func v1PodSpecPtrWithEmptyContainerName() *v1.PodSpec {
	return &v1.PodSpec{
		Containers: []v1.Container{
			{
				Image: "quay.io/test/image:v1",
			},
		},
	}
}
