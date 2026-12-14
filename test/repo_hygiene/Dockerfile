# Dockerfile for ensuring repo hygiene
#
# `docker build` should be run from this folder

FROM python:3.15.2@sha256:011aa1ec1331c5ebb4a68eb52c64fe5c8d086f3cd7c2b3ea059cf73e17a7a054
ADD ./requirements.txt /app/requirements.txt
RUN pip install -r /app/requirements.txt
RUN rm -rf __pycache__
ADD . /app
WORKDIR /app

ENTRYPOINT ["python", "repo_hygiene.py"]
